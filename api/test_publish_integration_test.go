package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresPublications(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, editor := versionAdmins(t, ctx, store)
	t.Run("Mixed", func(t *testing.T) { testPublishMixed(t, ctx, store, author, editor, 2) })
	t.Run("MixedV3", func(t *testing.T) { testPublishMixed(t, ctx, store, author, editor, 3) })
	t.Run("Publish", func(t *testing.T) { testPublishVersions(t, ctx, store, author, editor) })
	t.Run("Conflicts", func(t *testing.T) { testPublishConflicts(t, ctx, store, author, editor) })
	t.Run("VersionLimit", func(t *testing.T) { testPublishVersionLimit(t, ctx, store, author) })
	t.Run("SnapshotSize", func(t *testing.T) { testPublishSnapshotSize(t, ctx, store, author) })
	t.Run("Concurrent", func(t *testing.T) { testConcurrentPublish(t, ctx, store, author, editor) })
	t.Run("SharedKey", func(t *testing.T) { testConcurrentPublishKey(t, ctx, store, author) })
}

func testPublishSnapshotSize(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card := largeSnapshotTest(t, ctx, store, author)
	key := creationID("publication", t.Name(), "size").String()
	publish := func() *httptest.ResponseRecorder {
		t.Helper()
		current := getBuilderCard(t, ctx, author, card.ID)
		input := testPublishInput{snapshotRevisions: expectedSnapshot(&current)}
		return publicationRequest(t, author, card.ID, key, input)(ctx)
	}
	reject := func() {
		t.Helper()
		w := publish()
		checkQuestionHTTPError(t, w, 400, "test_validation_failed", "sections")
		if !strings.Contains(w.Body.String(), "8 МиБ") {
			t.Fatalf("в ответе не указан предел размера снимка: %s", w.Body)
		}
		checkPublicationCount(t, ctx, store.pool, card.ID, 0)
	}
	reject()

	// После удаления одного вопроса остаётся 8100 КиБ текста вопросов.
	// Лимит превышает только полный снимок 3/3 с описанием теста.
	extendSnapshotCard(t, ctx, author, *card)
	for _, query := range []string{
		"DELETE FROM test_questions WHERE test_id=$1 AND sort_order=11",
		"UPDATE tests SET data=data || jsonb_build_object('description', repeat('x', 128 * 1024)) WHERE id=$1",
	} {
		if _, err := store.pool.Exec(ctx, query, card.ID); err != nil {
			t.Fatal(err)
		}
	}
	reject()
	// Откат не занимает ключ операции и номер версии.
	if _, err := store.pool.Exec(ctx, "DELETE FROM test_questions WHERE test_id=$1 AND sort_order>1", card.ID); err != nil {
		t.Fatal(err)
	}
	if got := questionResult[testPublication](t, publish(), 201); got.Version != 1 {
		t.Fatalf("ожидалась первая публикация, получена версия %d", got.Version)
	}
}

func publicationRequest(t *testing.T, admin questionAdmin, id, key string, in testPublishInput) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	body := builderJSON(t, in)
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", testsPath+"/"+id+"/publish", body, key)
	}
}

func checkPublicationCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string, want int) {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM test_versions WHERE test_id=$1", id).Scan(&count); err != nil || count != want {
		t.Fatalf("получено %d публикаций вместо %d: %v", count, want, err)
	}
}

func testPublishVersions(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	fixture, _ := snapshotFixture(t)
	fields := testCreationFields(fixture.testInput)
	for i, input := range questionSamples() {
		q := author.create(t, ctx, input)
		fields.Sections[i/3].Items[i%3].QuestionID = q.ID
	}
	card := questionResult[testCard](t, author.request(ctx, "POST", testsPath, builderJSON(t, fields)), 201)
	in := testPublishInput{snapshotRevisions: expectedSnapshot(&card)}
	snapshot, err := store.previewSnapshot(ctx, card.ID, in.snapshotRevisions)
	if err != nil {
		t.Fatal(err)
	}
	firstCall := publicationRequest(t, author, card.ID, answerID1, in)
	w := firstCall(ctx)
	first := questionResult[testPublication](t, w, 201)
	checkBuilderJSON(t, first, w.Body.String())
	var authorID string
	if err := store.pool.QueryRow(ctx, "SELECT id::text FROM accounts WHERE login=$1", author.login).Scan(&authorID); err != nil {
		t.Fatal(err)
	}
	if first.ID != creationID("test_versions", authorID, answerID1).String() || first.TestID != card.ID ||
		first.Version != 1 || first.SourceRevision != card.Revision || first.PublishedAt.IsZero() ||
		first.PublishedBy != authorID || first.PublishedByLogin != author.login || first.RestoredFromVersionID != nil {
		t.Fatalf("неверные метаданные публикации: %s", w.Body)
	}
	after := getBuilderCard(t, ctx, author, card.ID)
	card.PublishedVersion, card.PublishedAt, card.HasUnpublishedChanges = &first.Version, &first.PublishedAt, false
	if !reflect.DeepEqual(card, after) {
		t.Fatal("публикация изменила конструктор или не отразилась в карточке")
	}

	// Новый ключ с актуальной версией разрешает осознанно выпустить тот же снимок.
	in.ExpectedPublishedVersion = &first.Version
	secondCall := publicationRequest(t, author, card.ID, answerID2, in)
	second := questionResult[testPublication](t, secondCall(ctx), 201)
	if second.Version != 2 || second.ID == first.ID || second.SourceRevision != first.SourceRevision {
		t.Fatalf("неверная вторая версия: %+v", second)
	}

	q := editor.read(t, ctx, in.QuestionRevisions[2].QuestionID)
	q.DefaultPoints, q.Content = "15.0000", ptr("Изменённая формулировка")
	editor.save(t, ctx, q)
	after = getBuilderCard(t, ctx, editor, card.ID)
	after.Name = "Новая редакция"
	updated := putBuilderCard(t, ctx, editor, after)
	if !updated.HasChangedQuestions || !updated.HasUnpublishedChanges {
		t.Fatal("правки вопроса и конструктора не отражены в карточке")
	}
	// Повтор обеих операций после правок не зависит от актуального состояния.
	if got := questionResult[testPublication](t, firstCall(ctx), 201); got != first {
		t.Fatal("изменились метаданные первой публикации при повторе")
	}
	slices.Reverse(in.QuestionRevisions)
	retry := publicationRequest(t, author, strings.ToUpper(card.ID), strings.ToUpper(answerID2), in)
	if got := questionResult[testPublication](t, retry(ctx), 201); got != second {
		t.Fatal("порядок редакций или регистр UUID повлиял на повтор второй публикации")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
	var same bool
	var raw json.RawMessage
	err = store.pool.QueryRow(ctx, `SELECT data, data = $2::jsonb AND data = (SELECT data FROM test_versions WHERE id=$3)
		FROM test_versions WHERE id=$1`, first.ID, snapshot, second.ID).Scan(&raw, &same)
	if err != nil || !same {
		t.Fatalf("сохранённые документы отличаются от исходного снимка: %v", err)
	}
	if _, problem := parseTestSnapshot(raw); problem != nil {
		t.Fatal(problem)
	}
}

func testPublishMixed(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin, schema int) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	q := author.create(t, ctx, questionSamples()[3])
	// В вариант попадёт только обязательный вопрос версии 1. Второй
	// вопрос всё равно определяет формат и должен пройти полную проверку.
	section := &card.Sections[0]
	count := 1
	section.SelectionMode, section.SelectionCount = "random", &count
	section.Items[0].IsRequired = true
	section.Items = append(section.Items, testItem{
		ID: creationID("test_questions", card.ID, "second").String(), QuestionID: q.ID,
		SortOrder: 2, Data: testQuestionData{"schema_version": json.RawMessage("1")},
	})
	var current testCard
	if schema == 3 {
		current = extendSnapshotCard(t, ctx, author, *card)
	} else {
		current = putBuilderCard(t, ctx, author, *card)
	}
	publish := func() func(context.Context) *httptest.ResponseRecorder {
		return publicationRequest(t, author, card.ID, card.ID, testPublishInput{snapshotRevisions: expectedSnapshot(&current)})
	}

	// Конкурирующая запись переводит вопрос на версию 2 с неполным диапазоном.
	results := blockedRequests(t, ctx, store.pool,
		`UPDATE questions SET data = $2::jsonb #- '{answers,0,upper_bound}' WHERE id=$1`,
		[]any{q.ID, numericDocumentV2}, publish(), snapshotRequest(store, &current))
	for _, w := range results {
		checkQuestionHTTPError(t, w, 409, "test_question_revision_conflict", "question_revisions")
		if conflict := questionResult[testConflict](t, w, 409); !slices.Equal(conflict.ChangedQuestions,
			[]changedTestQuestion{{q.ID, q.Title, q.Revision + 1}}) {
			t.Fatal("после снятия блокировки не получена новая редакция вопроса")
		}
	}
	current = getBuilderCard(t, ctx, editor, card.ID)
	for _, w := range []*httptest.ResponseRecorder{publish()(ctx), snapshotRequest(store, &current)(ctx)} {
		checkQuestionHTTPError(t, w, 400, "test_validation_failed", "sections[0].items[1].question.data.answers[0].upper_bound")
		if problem := questionResult[testError](t, w, 400); problem.QuestionID != q.ID {
			t.Fatal("в ошибке потерян UUID вопроса")
		}
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 0)

	if _, err := store.pool.Exec(ctx, "UPDATE questions SET data=$2 WHERE id=$1", q.ID, numericDocumentV2); err != nil {
		t.Fatal(err)
	}
	current = getBuilderCard(t, ctx, author, card.ID)
	preview, err := store.previewSnapshot(ctx, card.ID, expectedSnapshot(&current))
	if err != nil {
		t.Fatal(err)
	}
	if preview.SchemaVersion != schema || preview.GradingEngineVersion != schema || preview.Sections[0].Items[0].Question.Data.SchemaVersion != 1 {
		t.Fatal("неверный формат смешанного снимка")
	}
	checkBuilderJSON(t, preview.Sections[0].Items[1].Question.Data, numericDocumentV2)
	call := publish()
	first := questionResult[testPublication](t, call(ctx), 201)
	q = editor.read(t, ctx, q.ID)
	q.Data = json.RawMessage(strings.NewReplacer("999999999.999999", "123", `"max_attempts":3`, `"max_attempts":4`).Replace(numericDocumentV2))
	editor.save(t, ctx, q)
	if got := questionResult[testPublication](t, call(ctx), 201); got != first {
		t.Fatal("правка условия изменила результат повтора публикации")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 1)
	var same bool
	err = store.pool.QueryRow(ctx, "SELECT data = $2::jsonb FROM test_versions WHERE id=$1", first.ID, preview).Scan(&same)
	if err != nil || !same {
		t.Fatalf("публикация не сохранила исходный снимок предпросмотра: %v", err)
	}
	checkVersionPrivacy(t, ctx, editor, card.ID, "1")

	// Редакция конструктора не менялась. Новый выпуск должен забрать
	// правку условия даже у вопроса, который не попадёт в выборку.
	changed := getBuilderCard(t, ctx, editor, card.ID)
	if changed.Revision != current.Revision || changed.ChangedQuestionsCount != 1 || !changed.HasChangedQuestions {
		t.Fatal("правка условия после выпуска не отражена в карточке")
	}
	second := publishForRestore(t, ctx, author, &changed, first.ID)
	latest := getBuilderCard(t, ctx, editor, card.ID)
	if second.Version != 2 || latest.ChangedQuestionsCount != 0 || latest.HasChangedQuestions {
		t.Fatal("после повторной публикации остались изменения вопросов")
	}
	err = store.pool.QueryRow(ctx, `SELECT a.data = $3::jsonb AND a.source_revision = b.source_revision
		AND b.data #> '{sections,0,items,1,question,data}' = $4::jsonb
		AND a.data #> '{sections,0,items,0}' = b.data #> '{sections,0,items,0}'
		FROM test_versions a, test_versions b WHERE a.id=$1 AND b.id=$2`,
		first.ID, second.ID, preview, q.Data).Scan(&same)
	if err != nil || !same {
		t.Fatalf("повторный выпуск изменил историю или потерял новое условие: %v", err)
	}
	if schema == 3 {
		err = store.pool.QueryRow(ctx, `SELECT a.data #>> '{sections,0,items,0,effective_max_answer_attempts}' = '5'
			AND a.data #>> '{sections,0,items,1,effective_max_answer_attempts}' = '3'
			AND b.data #>> '{sections,0,items,1,effective_max_answer_attempts}' = '4'
			FROM test_versions a, test_versions b WHERE a.id=$1 AND b.id=$2`, first.ID, second.ID).Scan(&same)
		if err != nil || !same {
			t.Fatalf("не сохранены ограничения размещений до выборки: %v", err)
		}
	}
}

func testPublishConflicts(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	in := testPublishInput{snapshotRevisions: expectedSnapshot(card)}
	post := func(id string, input testPublishInput) *httptest.ResponseRecorder {
		return publicationRequest(t, author, id, answerID3, input)(ctx)
	}
	checkQuestionHTTPError(t, post(snapshotTestID, in), 404, "test_not_found", "id")
	stale := in
	stale.Revision++
	checkQuestionHTTPError(t, post(card.ID, stale), 409, "test_revision_conflict", "revision")
	one := 1
	previous := in
	previous.ExpectedPublishedVersion = &one
	checkQuestionHTTPError(t, post(card.ID, previous), 409, "test_published_version_conflict", "expected_published_version")
	changed := in
	changed.QuestionRevisions = []testQuestionRevision{{q.ID, q.Revision + 1}}
	duplicate := in
	duplicate.QuestionRevisions = slices.Repeat(in.QuestionRevisions, 2)
	missing := in
	missing.QuestionRevisions = []testQuestionRevision{}
	for _, invalid := range []testPublishInput{changed, duplicate, missing} {
		w := post(card.ID, invalid)
		checkQuestionHTTPError(t, w, 409, "test_question_revision_conflict", "question_revisions")
		conflict := questionResult[testConflict](t, w, 409)
		checkBuilderJSON(t, conflict, w.Body.String())
		if !slices.Equal(conflict.ChangedQuestions, []changedTestQuestion{{q.ID, q.Title, q.Revision}}) {
			t.Fatalf("неверные сведения о вопросе: %s", w.Body)
		}
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 0)
	first := questionResult[testPublication](t, post(card.ID, in), 201)
	for _, invalid := range []testPublishInput{stale, previous, changed, duplicate, missing} {
		checkQuestionHTTPError(t, post(card.ID, invalid), 409, "test_publication_conflict", "Idempotency-Key")
	}
	other, _ := singleSnapshotTest(t, ctx, store, author)
	checkQuestionHTTPError(t, post(other.ID, in), 409, "test_publication_conflict", "Idempotency-Key")
	checkPublicationCount(t, ctx, store.pool, other.ID, 0)

	// Один и тот же UUID операции в разных аккаунтах независим.
	call := publicationRequest(t, editor, card.ID, answerID3, previous)
	second := questionResult[testPublication](t, call(ctx), 201)
	if second.Version != 2 || second.PublishedBy == first.PublishedBy || second.PublishedByLogin != editor.login {
		t.Fatalf("вторая публикация записана не от имени редактора: %+v", second)
	}
	q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1}
	q = editor.save(t, ctx, q)
	// Одновременно устарели и номер публикации, и редакция вопроса.
	w := publicationRequest(t, editor, card.ID, answerID1, previous)(ctx)
	checkQuestionHTTPError(t, w, 409, "test_published_version_conflict", "expected_published_version")
	checkQuestionResponse(t, w, 409, string(publicationExamples(t)["version-conflict"]))
	in.ExpectedPublishedVersion = &second.Version
	in.QuestionRevisions[0].Revision = q.Revision
	w = publicationRequest(t, editor, card.ID, answerID1, in)(ctx)
	checkQuestionHTTPError(t, w, 400, "test_validation_failed", builderFirstItem+"question.status")
	if problem := questionResult[testError](t, w, 400); problem.QuestionID != q.ID {
		t.Fatal("в отказе не указан архивный вопрос")
	}
	if got := questionResult[testPublication](t, call(ctx), 201); got != second {
		t.Fatal("архивирование вопроса помешало повтору операции")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
}

func testPublishVersionLimit(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	previous := math.MaxInt32 - 1
	in := testPublishInput{snapshotRevisions: expectedSnapshot(card), ExpectedPublishedVersion: &previous}
	snapshot, err := store.previewSnapshot(ctx, card.ID, in.snapshotRevisions)
	if err != nil {
		t.Fatal(err)
	}
	// Разрыв в нумерации отличает max(version) от количества строк.
	_, err = store.pool.Exec(ctx, `INSERT INTO test_versions
		(test_id, version, source_revision, published_by, published_by_login, data)
		SELECT $1, $2, $3, id, login, $4 FROM accounts WHERE login=$5`,
		card.ID, previous, card.Revision, snapshot, author.login)
	if err != nil {
		t.Fatal(err)
	}
	lastCall := publicationRequest(t, author, card.ID, snapshotTestID, in)
	last := questionResult[testPublication](t, lastCall(ctx), 201)
	if last.Version != math.MaxInt32 {
		t.Fatalf("ожидался предельный номер версии, получен %d", last.Version)
	}
	in.ExpectedPublishedVersion = &last.Version
	w := publicationRequest(t, author, card.ID, gapQuestionID, in)(ctx)
	checkQuestionHTTPError(t, w, 400, "test_validation_failed", "expected_published_version")
	if got := questionResult[testPublication](t, lastCall(ctx), 201); got != last {
		t.Fatal("предел номера версии помешал повторному чтению публикации")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
}

func testConcurrentPublish(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	in := testPublishInput{snapshotRevisions: expectedSnapshot(card)}
	const lock = "SELECT id FROM tests WHERE id=$1 FOR UPDATE"
	key := creationID("publication", t.Name(), "same").String()
	call := publicationRequest(t, author, card.ID, key, in)
	results := blockedRequests(t, ctx, store.pool, lock, []any{card.ID}, call, call)
	first := questionResult[testPublication](t, results[0], 201)
	if got := questionResult[testPublication](t, results[1], 201); got != first || first.Version != 1 {
		t.Fatal("два запроса одной операции вернули разные публикации")
	}
	checkPublicationCount(t, ctx, store.pool, card.ID, 1)
	in.ExpectedPublishedVersion = &first.Version
	results = blockedRequests(t, ctx, store.pool, lock, []any{card.ID},
		publicationRequest(t, author, card.ID, creationID("publication", t.Name(), "author").String(), in),
		publicationRequest(t, editor, card.ID, creationID("publication", t.Name(), "editor").String(), in))
	if results[0].Code != 201 {
		slices.Reverse(results)
	}
	if got := questionResult[testPublication](t, results[0], 201); got.Version != 2 {
		t.Fatalf("неверный номер публикации %d", got.Version)
	}
	checkQuestionHTTPError(t, results[1], 409, "test_published_version_conflict", "expected_published_version")
	checkPublicationCount(t, ctx, store.pool, card.ID, 2)
}

func testConcurrentPublishKey(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	other := newQuestionTest(t, ctx, store.pool, "T2", "Другой тест", "archive")
	if _, err := store.pool.Exec(ctx, insertPlacement, other.ID, other.SectionID, q.ID, nil); err != nil {
		t.Fatal(err)
	}
	// Одинаковые редакции и вопрос, но разные родительские блокировки.
	// Оба запроса проверят свободный ключ до снятия блокировки вопроса.
	key := creationID("publication", t.Name(), "shared").String()
	in := testPublishInput{snapshotRevisions: expectedSnapshot(card)}
	results := blockedRequests(t, ctx, store.pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE", []any{q.ID},
		publicationRequest(t, author, card.ID, key, in), publicationRequest(t, author, other.ID, key, in))
	if results[0].Code != 201 {
		slices.Reverse(results)
	}
	winner := questionResult[testPublication](t, results[0], 201)
	checkQuestionHTTPError(t, results[1], 409, "test_publication_conflict", "Idempotency-Key")
	for _, id := range []string{card.ID, other.ID} {
		want := 0
		if id == winner.TestID {
			want = 1
		}
		checkPublicationCount(t, ctx, store.pool, id, want)
	}
}
