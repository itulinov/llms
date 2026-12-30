package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresRestore(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, editor := versionAdmins(t, ctx, store)
	t.Run("History", func(t *testing.T) { testRestoreHistory(t, ctx, store, author, editor) })
	t.Run("HistoryV3", func(t *testing.T) { testRestoreHistoryV3(t, ctx, store, author, editor) })
	t.Run("AttemptHistory", func(t *testing.T) { testPublishedAttemptHistory(t, ctx, store, author, editor) })
	t.Run("Conflicts", func(t *testing.T) { testRestoreConflicts(t, ctx, store, author) })
	t.Run("Damaged", func(t *testing.T) { testRestoreDamaged(t, ctx, store, author) })
	t.Run("Concurrent", func(t *testing.T) { testConcurrentRestore(t, ctx, store, author, editor) })
	t.Run("SharedKey", func(t *testing.T) { testConcurrentRestoreKey(t, ctx, store, author) })
}

func testPublishedAttemptHistory(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
	card.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: "best", AllowAfterPass: true}
	limit := 2
	card.Sections[0].Items[0].MaxAnswerAttempts = &limit
	saved := putBuilderCard(t, ctx, author, *card)
	first := publishForRestore(t, ctx, author, &saved, card.ID)
	p := startPublishedSession(t, ctx, store.pool, first)
	p.send(t, 1, answerStep(`{"text":"Ошибка"}`))
	p.send(t, 2, answerStep(`{"text":"  Эталон  с пробелами "}`))
	p.out = p.finish(t, 3*time.Second, p.request(finishStep("null")))
	p.next(t, fixtureStore(store.pool, 4*time.Second), answerID2)
	p.send(t, 5, answerStep(`{"text":"Другой ответ"}`))

	// Во второй попытке уже принят ответ. Изменяем и эталон, и стоимость,
	// и ФИО. Первая попытка и активный вариант должны пережить новую публикацию.
	before := publishedHistory(t, ctx, store.pool, first)
	unchanged := func(operation string) {
		t.Helper()
		if publishedHistory(t, ctx, store.pool, first) != before {
			t.Fatalf("%s изменила историю назначения", operation)
		}
		p.checkState(t)
	}
	q.DefaultPoints = "18.1250"
	q.Data = validationInput(questionGapFill, textElement(answerID1, "Другой ответ"), "").Data
	editor.save(t, ctx, q)
	unchanged("Правка банка")
	current := getBuilderCard(t, ctx, editor, card.ID)
	current.Name, current.Data.Attempts.ResultPolicy = "Другой тест", "last"
	current = putBuilderCard(t, ctx, editor, current)
	unchanged("Правка конструктора")
	second := publishForRestore(t, ctx, editor, &current, first.ID)
	unchanged("Новая публикация")
	if _, err := store.pool.Exec(ctx, "UPDATE collaborators SET lastname='Новая фамилия' WHERE id=$1", p.owner); err != nil {
		t.Fatal(err)
	}
	unchanged("Смена фамилии")

	p.out = p.finish(t, 6*time.Second, p.request(finishStep("null")))
	if !p.out.assignment.IsFinal || p.out.creditedResult.AttemptNumber != 1 || p.out.result.Score != "0.0000" {
		t.Fatal("применены новые правила вместо правил первой публикации")
	}
	var intact bool
	err := store.pool.QueryRow(ctx, `SELECT r.test_version_id=$2 AND r.attempts_started=2 AND r.score=9.8765
		AND r.collaborator_fullname='Ученик' AND c.fullname='Новая фамилия'
		AND (SELECT count(*)=7 FROM test_assignment_commands WHERE assignment_id=r.id)
		AND (SELECT count(*)=3 AND count(*) FILTER (WHERE e.is_correct)=1
			AND count(DISTINCT b.attempt_id)=2 AND bool_and(b.question_revision=$3 AND b.max_score=9.8765)
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
			WHERE b.assignment_id=r.id)
		FROM v_test_results r JOIN collaborators c ON c.id=r.collaborator_id WHERE r.id=$1`,
		p.id, first.ID, q.Revision).Scan(&intact)
	if err != nil || !intact {
		t.Fatalf("не сохранились кадровый снимок, ответы или зачёт первой попытки: %v", err)
	}
	before = publishedHistory(t, ctx, store.pool, first)
	restored := questionResult[testPublication](t, restoreRequest(author, card.ID, 1, 2, second.ID)(ctx), 201)
	if restored.RestoredFromVersionID == nil || *restored.RestoredFromVersionID != first.ID {
		t.Fatal("не восстановлена первая публикация")
	}
	unchanged("Операция восстановления")
}

func testRestoreHistoryV3(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	current := extendSnapshotCard(t, ctx, author, *card)
	second := publishForRestore(t, ctx, author, &current, first.ID)
	// У старого вопроса одна попытка. Новая редакция банка и текущий
	// конструктор не должны влиять на проверку ни одной из двух версий.
	q.Data = []byte(gapDocumentV2)
	editor.save(t, ctx, q)
	current.Data.Attempts.ResultPolicy = "best"
	current = putBuilderCard(t, ctx, editor, current)

	// Повреждение фактического лимита и несовместимый алгоритм должны
	// блокировать и просмотр, и копирование исходного документа.
	_, err := store.pool.Exec(ctx, `INSERT INTO test_versions
		(test_id, version, source_revision, published_by, published_by_login, data)
		SELECT test_id, broken.version, source_revision, published_by, published_by_login, broken.data
		FROM test_versions p CROSS JOIN LATERAL (VALUES
			(3, jsonb_set(p.data, '{sections,0,items,0,effective_max_answer_attempts}', '1')),
			(4, jsonb_set(p.data, '{grading_engine_version}', '2'))
		) broken(version, data) WHERE p.id=$1`, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, code := range []string{"test_snapshot_invalid", "test_unsupported_grading_engine_version"} {
		path := fmt.Sprintf("%s/%s/versions/%d", testsPath, card.ID, i+3)
		checkQuestionHTTPError(t, author.request(ctx, "GET", path, nil), 400, code, "version")
		checkQuestionHTTPError(t, restoreRequest(author, card.ID, i+3, 4, second.ID)(ctx), 400, code, "version")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 4)
	for i, source := range []testPublication{first, second} {
		call := restoreRequest(editor, card.ID, source.Version, 4+i, source.ID)
		restored := questionResult[testPublication](t, call(ctx), 201)
		if retry := questionResult[testPublication](t, call(ctx), 201); !reflect.DeepEqual(retry, restored) {
			t.Fatal("повтор восстановления создал другую версию")
		}
		var same bool
		var schema int
		err := store.pool.QueryRow(ctx, `SELECT src.data::text = dst.data::text AND src.source_revision = dst.source_revision,
			(src.data->>'schema_version')::int FROM test_versions src JOIN test_versions dst ON dst.restored_from_version_id=src.id
			WHERE src.id=$1 AND dst.id=$2`, source.ID, restored.ID).Scan(&same, &schema)
		if err != nil || !same || schema != []int{1, 3}[i] || restored.SourceRevision != source.SourceRevision {
			t.Fatalf("при восстановлении публикации %d изменился исходный документ или редакция: %v", source.Version, err)
		}
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 6)
	if after := getBuilderCard(t, ctx, author, card.ID); after.Revision != current.Revision ||
		!reflect.DeepEqual(after.testInput, current.testInput) {
		t.Fatal("восстановление изменило текущий конструктор")
	}
}

func restoreRequest(admin questionAdmin, id string, version, expected int, key string) func(context.Context) *httptest.ResponseRecorder {
	path := fmt.Sprintf("%s/%s/versions/%d/restore", testsPath, id, version)
	body := fmt.Appendf(nil, `{"expected_published_version":%d}`, expected)
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", path, body, key)
	}
}

func publishForRestore(t *testing.T, ctx context.Context, admin questionAdmin, card *testCard, key string) testPublication {
	t.Helper()
	in := testPublishInput{snapshotRevisions: expectedSnapshot(card), ExpectedPublishedVersion: card.PublishedVersion}
	return questionResult[testPublication](t, publicationRequest(t, admin, card.ID, key, in)(ctx), 201)
}

// Завершённое назначение относится к первой версии, ожидающее — к третьей.
// В ответе сохраняем исходную редакцию вопроса и баллы первой публикации.
func seedRestoreAssignments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string) {
	t.Helper()
	_, err := pool.Exec(ctx, `
		WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Петров') RETURNING id)
		INSERT INTO test_assignments(test_id, test_version_id, collaborator_id, source_type, creation_method, assignment_key)
			SELECT v.test_id, v.id, p.id, 'manual', 'manual', CASE v.version WHEN 1 THEN 'done' ELSE 'pending' END
			FROM test_versions v CROSS JOIN person p WHERE v.test_id=$1 AND v.version IN (1,3);
		`+startPublishedFixture+`
		INSERT INTO test_assignment_answers(assignment_id, attempt_id, section_position, max_answer_attempts, question_id, question_revision, section_id, item_id,
			position, max_score, score, is_correct, started_at, answered_at, answer)
			SELECT a.id, p.id, 1, 1, (item->>'question_id')::uuid, (item->>'question_revision')::bigint,
				(v.data #>> '{sections,0,id}')::uuid, (item->>'id')::uuid, 1,
				(item->>'effective_points')::numeric, (item->>'effective_points')::numeric, true, now(), now(),
				jsonb_build_object('schema_version', 1, 'text', item #>> '{question,data,answers,0,text}')
			FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
			JOIN test_assignment_attempts p ON p.assignment_id=a.id
			CROSS JOIN LATERAL (SELECT v.data #> '{sections,0,items,0}' AS item) issued
			WHERE a.assignment_key='done';
		`+finishPublishedFixture,
		pgx.QueryExecModeSimpleProtocol, id)
	if err != nil {
		t.Fatal(err)
	}
}

func restoreState(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var state string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(v ORDER BY version) FROM test_versions v WHERE test_id=$1 AND version<=3),
		`+assignmentHistorySQL+`
	)::text WHERE EXISTS (SELECT FROM v_test_results WHERE test_id=$1 AND version=1 AND is_passed AND score=9.8765)
		AND EXISTS (SELECT FROM v_test_assignments WHERE test_id=$1 AND version=3 AND status='assigned')
		AND EXISTS (SELECT FROM v_test_question_statistics WHERE correct_count=1)`, id).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func testRestoreHistory(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	current := getBuilderCard(t, ctx, author, card.ID)
	current.Name = "Новая редакция теста"
	current = putBuilderCard(t, ctx, author, current)
	second := publishForRestore(t, ctx, author, &current, first.ID)
	q.Content, q.DefaultPoints = ptr("Другая формулировка"), "18.1250"
	q.Data = []byte(gapDocumentV2)
	q = editor.save(t, ctx, q)
	current = getBuilderCard(t, ctx, editor, card.ID)
	third := publishForRestore(t, ctx, author, &current, second.ID)
	seedRestoreAssignments(t, ctx, store.pool, card.ID)
	q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1}
	q = editor.save(t, ctx, q)
	current = getBuilderCard(t, ctx, editor, card.ID)
	before := restoreState(t, ctx, store.pool, card.ID)

	var editorID string
	if err := store.pool.QueryRow(ctx, "SELECT id::text FROM accounts WHERE login=$1", editor.login).Scan(&editorID); err != nil {
		t.Fatal(err)
	}
	call := restoreRequest(editor, card.ID, 1, 3, answerID1)
	w := call(ctx)
	fourth := questionResult[testPublication](t, w, 201)
	checkBuilderJSON(t, fourth, w.Body.String())
	if fourth.Version != 4 || fourth.TestID != card.ID || fourth.SourceRevision != first.SourceRevision ||
		fourth.SourceRevision == current.Revision || fourth.RestoredFromVersionID == nil || *fourth.RestoredFromVersionID != first.ID ||
		fourth.ID != creationID("test_versions", editorID, answerID1).String() ||
		fourth.PublishedBy != editorID || fourth.PublishedByLogin != editor.login ||
		!fourth.PublishedAt.After(third.PublishedAt) {
		t.Fatalf("неверные метаданные восстановления: %s", w.Body)
	}
	current.PublishedVersion, current.PublishedAt = &fourth.Version, &fourth.PublishedAt
	current.HasUnpublishedChanges = true
	if !reflect.DeepEqual(current, getBuilderCard(t, ctx, editor, card.ID)) || !reflect.DeepEqual(q, author.read(t, ctx, q.ID)) {
		t.Fatal("восстановление изменило конструктор, банк вопросов или признаки изменений")
	}

	// После архивирования вопроса восстанавливаем снимок 2/2 и сверяем
	// документ целиком, включая поля, недоступные при просмотре истории.
	fifth := questionResult[testPublication](t, restoreRequest(author, card.ID, 3, 4, answerID1)(ctx), 201)
	var same bool
	err := store.pool.QueryRow(ctx, `SELECT copy.data::text = src.data::text AND copy.source_revision = src.source_revision
		AND src.data->>'schema_version' = '2' AND src.data->>'grading_engine_version' = '2'
		AND src.data #> '{sections,0,items,0,question,data}' = $3::jsonb
		FROM test_versions copy JOIN test_versions src ON src.id = copy.restored_from_version_id
		WHERE copy.id=$1 AND src.id=$2`, fifth.ID, third.ID, gapDocumentV2).Scan(&same)
	if err != nil || !same {
		t.Fatalf("восстановление изменило документ версии 2 или исходную редакцию: %v", err)
	}
	restored := getBuilderCard(t, ctx, editor, card.ID)
	if restored.HasUnpublishedChanges || !restored.HasArchivedQuestions || restored.ChangedQuestionsCount != 1 {
		t.Fatal("после восстановления не различаются редакция конструктора и архивирование вопроса")
	}
	for _, version := range []string{"4", "5"} {
		checkVersionPrivacy(t, ctx, editor, card.ID, version)
	}

	// Восстанавливаем саму копию первой публикации.
	sixth := questionResult[testPublication](t, restoreRequest(author, card.ID, 4, 5, answerID2)(ctx), 201)
	if sixth.Version != 6 || sixth.RestoredFromVersionID == nil || *sixth.RestoredFromVersionID != fourth.ID {
		t.Fatalf("потерян непосредственный источник восстановления: %+v", sixth)
	}
	if retry := questionResult[testPublication](t, call(ctx), 201); !reflect.DeepEqual(retry, fourth) {
		t.Fatal("повтор после последующих восстановлений вернул другую публикацию")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 6)
	var copies []int32
	err = store.pool.QueryRow(ctx, `SELECT array_agg(v.version ORDER BY v.version)
		FROM test_versions v JOIN test_versions src ON src.id=$1 AND v.test_id=src.test_id
		WHERE v.data=src.data AND v.source_revision=src.source_revision`, first.ID).Scan(&copies)
	if err != nil || !slices.Equal(copies, []int32{1, 4, 6}) {
		t.Fatalf("первоначальный снимок с эталоном и баллами ожидался в версиях 1, 4 и 6, получены %v: %v", copies, err)
	}
	if before != restoreState(t, ctx, store.pool, card.ID) {
		t.Fatal("изменились прежние публикации, назначения, ответы, результаты или статистика")
	}
}

func testRestoreConflicts(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	card.PublishedVersion = &first.Version
	second := publishForRestore(t, ctx, author, card, first.ID)
	other, _ := singleSnapshotTest(t, ctx, store, author)
	latest := publishForRestore(t, ctx, author, other, other.ID)

	post := func(id string, source, expected int, key string) *httptest.ResponseRecorder {
		return restoreRequest(author, id, source, expected, key)(ctx)
	}
	checkQuestionHTTPError(t, post(snapshotTestID, 1, 2, second.ID), 404, "test_not_found", "id")
	// У другого теста существует только первая версия.
	checkQuestionHTTPError(t, post(other.ID, 2, 1, second.ID), 404, "test_version_not_found", "version")
	checkQuestionHTTPError(t, post(card.ID, 1, 1, second.ID), 409, "test_published_version_conflict", "expected_published_version")
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
	questionResult[testPublication](t, post(card.ID, 1, 2, second.ID), 201)
	for _, w := range []*httptest.ResponseRecorder{
		post(card.ID, 2, 2, second.ID),
		post(card.ID, 1, 3, second.ID),
		post(other.ID, 1, 2, second.ID),
		post(card.ID, 1, 1, first.ID),
		publicationRequest(t, author, card.ID, second.ID, testPublishInput{
			snapshotRevisions: expectedSnapshot(card), ExpectedPublishedVersion: &second.Version,
		})(ctx),
	} {
		checkQuestionHTTPError(t, w, 409, "test_publication_conflict", "Idempotency-Key")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 3)
	checkPublicationCount(t, ctx, store.pool, other.ID, 1)
	// Прямой запрос API допускает в качестве источника и последнюю версию.
	restored := questionResult[testPublication](t, post(other.ID, 1, 1, latest.ID), 201)
	if restored.Version != 2 || restored.RestoredFromVersionID == nil || *restored.RestoredFromVersionID != latest.ID {
		t.Fatal("не удалось скопировать последнюю версию")
	}
}

func testRestoreDamaged(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	codes := insertDamagedVersions(t, ctx, store.pool, first)
	latest := len(codes) + 1
	for i, code := range codes {
		w := restoreRequest(author, card.ID, i+2, latest, first.ID)(ctx)
		checkQuestionHTTPError(t, w, 400, code, "version")
		if strings.Contains(w.Body.String(), "Секрет") || strings.Contains(w.Body.String(), "Эталон") {
			t.Fatalf("ошибка восстановления раскрывает содержимое снимка: %s", w.Body)
		}
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, latest)
	// Ошибки не занимают ключ и не мешают восстановлению целой версии.
	got := questionResult[testPublication](t, restoreRequest(author, card.ID, 1, latest, first.ID)(ctx), 201)
	if got.Version != latest+1 || got.RestoredFromVersionID == nil || *got.RestoredFromVersionID != first.ID {
		t.Fatalf("не удалось восстановить исправную версию: %+v", got)
	}
}

func testConcurrentRestore(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	card.PublishedVersion = &first.Version
	second := publishForRestore(t, ctx, author, card, first.ID)

	const lock = "SELECT id FROM tests WHERE id=$1 FOR UPDATE"
	call := restoreRequest(editor, card.ID, 1, 2, second.ID)
	results := blockedRequests(t, ctx, store.pool, lock, []any{card.ID}, call, call)
	third := questionResult[testPublication](t, results[0], 201)
	if got := questionResult[testPublication](t, results[1], 201); third.Version != 3 || !reflect.DeepEqual(got, third) {
		t.Fatal("одновременный повтор восстановления вернул разные публикации")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 3)

	in := testPublishInput{snapshotRevisions: expectedSnapshot(card), ExpectedPublishedVersion: &third.Version}
	results = blockedRequests(t, ctx, store.pool, lock, []any{card.ID},
		publicationRequest(t, author, card.ID, third.ID, in), restoreRequest(editor, card.ID, 2, 3, third.ID))
	if results[0].Code != 201 {
		slices.Reverse(results)
	}
	winner := questionResult[testPublication](t, results[0], 201)
	if winner.Version != 4 || winner.TestID != card.ID {
		t.Fatalf("неверная публикация после конкурентной записи: %+v", winner)
	}
	checkQuestionHTTPError(t, results[1], 409, "test_published_version_conflict", "expected_published_version")
	checkPublicationCount(t, ctx, store.pool, card.ID, 4)
}

func testConcurrentRestoreKey(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	card.PublishedVersion = &first.Version
	second := publishForRestore(t, ctx, author, card, first.ID)
	other, _ := singleSnapshotTest(t, ctx, store, author)
	source := publishForRestore(t, ctx, author, other, other.ID)

	// Незавершённая публикация другого теста ещё не видна при проверке
	// повтора. Восстановление ждёт её фиксации на уникальном индексе id.
	operation := creationID("test_versions", first.PublishedBy, second.ID)
	results := blockedRequests(t, ctx, store.pool, `INSERT INTO test_versions
		(id, test_id, version, source_revision, published_by, published_by_login, data)
		SELECT $1, test_id, 2, source_revision, published_by, published_by_login, data
		FROM test_versions WHERE id=$2`, []any{operation, source.ID},
		restoreRequest(author, card.ID, 1, 2, second.ID))
	checkQuestionHTTPError(t, results[0], 409, "test_publication_conflict", "Idempotency-Key")
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
	checkPublicationCount(t, ctx, store.pool, other.ID, 2)
}
