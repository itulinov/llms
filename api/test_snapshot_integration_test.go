package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresSnapshots(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	author, editor := questionAdmins(t, ctx, pool)
	store := pgTestStore{pool}
	ctx = context.WithValue(ctx, userKey{}, user{Login: author.login, Role: "admin"})
	t.Run("Ready", func(t *testing.T) { testSnapshotReady(t, ctx, store, author) })
	t.Run("Invalid", func(t *testing.T) { testSnapshotInvalid(t, ctx, store, author) })
	t.Run("Revisions", func(t *testing.T) { testSnapshotRevisions(t, ctx, store, author, editor) })
	t.Run("LocksAndRollback", func(t *testing.T) { testSnapshotLocks(t, ctx, store, author) })
	t.Run("ConcurrentPlacements", func(t *testing.T) { testSnapshotPlacements(t, ctx, store, author) })
	t.Run("ConcurrentBank", func(t *testing.T) { testSnapshotBank(t, ctx, store, author, editor) })
	t.Run("PreviewSize", func(t *testing.T) {
		card := largeSnapshotTest(t, ctx, store, author)
		got, err := store.previewSnapshot(ctx, card.ID, expectedSnapshot(card))
		if got != nil || !errors.Is(err, errSnapshotSize) {
			t.Fatalf("ожидался отказ при чтении вопросов, получено %v", err)
		}
	})
}

func largeSnapshotTest(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) *testCard {
	t.Helper()
	card, q := singleSnapshotTest(t, ctx, store, author)
	// Каждый вопрос помещается в отдельный запрос записи. Вместе подсказки
	// и объяснения превышают лимит ещё до сборки снимка.
	_, err := store.pool.Exec(ctx, `WITH added AS (
		INSERT INTO questions(title, type, status, content, data)
		SELECT title, type, status, content,
			$4::jsonb || jsonb_build_object('hint', repeat('x', 450 * 1024),
				'feedback', jsonb_build_object('explanation', repeat('y', 450 * 1024)))
		FROM questions CROSS JOIN generate_series(1, 10) WHERE id = $1
		RETURNING id
	)
	INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
	SELECT $2, $3, id, row_number() OVER (ORDER BY id) + 1 FROM added`,
		q.ID, card.ID, card.Sections[0].ID, gapDocumentV2)
	if err != nil {
		t.Fatal(err)
	}
	card, err = store.read(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func expectedSnapshot(card *testCard) snapshotRevisions {
	expected := snapshotRevisions{Revision: card.Revision, QuestionRevisions: []testQuestionRevision{}}
	for _, section := range card.Sections {
		for _, item := range section.Items {
			expected.QuestionRevisions = append(expected.QuestionRevisions, testQuestionRevision{item.QuestionID, item.QuestionRevision})
		}
	}
	return expected
}

func singleSnapshotTest(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) (*testCard, savedQuestion) {
	t.Helper()
	q := author.create(t, ctx, questionSamples()[2])
	test := newQuestionTest(t, ctx, store.pool, "T", "Проверка снимка", "draft")
	if _, err := store.pool.Exec(ctx, insertPlacement, test.ID, test.SectionID, q.ID, nil); err != nil {
		t.Fatal(err)
	}
	card, err := store.read(ctx, test.ID)
	if err != nil {
		t.Fatal(err)
	}
	return card, q
}

func extendSnapshotCard(t *testing.T, ctx context.Context, author questionAdmin, card testCard) testCard {
	t.Helper()
	total, part := testNumber("9.8765"), testNumber("0.0000")
	show, hide, limit := true, false, 5
	card.Data.SchemaVersion, card.Data.PassingMode = 2, "points"
	card.PassingPercent, card.PassingPoints = nil, &total
	card.Data.Attempts = &testAttempts{Limit: 3, AllowAfterPass: true, IntervalSeconds: 61, ResultPolicy: "last"}
	card.Data.Navigation.ShowQuestionMap = &show
	section := &card.Sections[0]
	section.Data.SchemaVersion, section.Data.PassingMode = 2, "points"
	section.PassingPercent, section.PassingPoints = nil, &part
	section.Data.Navigation.ShowQuestionMap = &hide
	section.Items[0].MaxAnswerAttempts = &limit
	return putBuilderCard(t, ctx, author, card)
}

func testSnapshotReady(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	fixture, _ := snapshotFixture(t)
	in := testCreationFields(fixture.testInput)
	for i, input := range questionSamples() {
		q := author.create(t, ctx, input)
		in.Sections[i/3].Items[i%3].QuestionID = q.ID
	}
	// UUID разделов идут в порядке, обратном sort_order.
	card, err := store.create(ctx, in, "")
	if err != nil {
		t.Fatal(err)
	}
	expected := expectedSnapshot(card)
	slices.Reverse(expected.QuestionRevisions)
	preview, err := store.previewSnapshot(ctx, card.ID, expected)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Test.PassingPercent == nil || *preview.Test.PassingPercent != "0.00" ||
		preview.Test.Revision != card.Revision || preview.Test.Status != "draft" || len(preview.Sections) != 2 {
		t.Fatalf("потеряны настройки теста: %+v", preview.Test)
	}
	for i, section := range preview.Sections {
		if section.ID != card.Sections[i].ID || len(section.Items) != 3 {
			t.Fatalf("изменились порядок или состав раздела %d", i)
		}
		for j, item := range section.Items {
			want := card.Sections[i].Items[j]
			if item.ID != want.ID || item.Question.ID != want.QuestionID || item.Question.Revision != want.QuestionRevision ||
				item.PointsSource != want.PointsSource || item.EffectivePoints != want.EffectivePoints ||
				item.Question.Type != want.QuestionType || !reflect.DeepEqual(item.Data, want.Data) {
				t.Fatalf("изменились данные размещения %d.%d", i, j)
			}
		}
	}
	raw := builderJSON(t, preview)
	if _, problem := parseTestSnapshot(raw); problem != nil {
		t.Fatal(problem)
	}
	err = store.withLockedTest(ctx, card.ID, testForUpdate, func(current *lockedTest) error {
		publish, err := current.snapshot(ctx, expected)
		if err != nil {
			return err
		}
		if !bytes.Equal(builderJSON(t, publish), raw) {
			return errors.New("снимки публикации и предпросмотра различаются")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if after, err := store.read(ctx, card.ID); err != nil || !reflect.DeepEqual(after, card) {
		t.Fatalf("сборка снимка изменила карточку: %v", err)
	}
	if got, err := store.previewSnapshot(ctx, snapshotTestID, expected); got != nil || !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("неизвестный тест: %v", err)
	}
}

func testSnapshotInvalid(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	for _, tc := range []struct {
		name, query, field string
		question           bool
	}{
		{"Passing", "UPDATE tests SET passing_percent=null WHERE id=$1", "passing_percent", false},
		{"Time", `UPDATE tests SET completion_period_days=7, data='{"schema_version":1,"deadline_policy":"soft"}'
			WHERE id=$1`, "time_limit_seconds", false},
		{"Scale", `UPDATE tests SET data='{"schema_version":1,"grading_scale":{"enabled":true}}' WHERE id=$1`,
			testBoundariesField, false},
		{"Navigation", `UPDATE test_sections SET data='{"schema_version":1,"navigation":{"mode":"invalid"}}'
			WHERE test_id=$1`, "sections[0].data.navigation.mode", false},
		{"Selection", "UPDATE test_sections SET selection_mode='random', selection_count=2 WHERE test_id=$1",
			"sections[0].selection_count", false},
		{"Placement", `UPDATE test_questions SET data='{"schema_version":2}' WHERE test_id=$1`, builderFirstItem + "data.schema_version", true},
		{"Active", `WITH invalid AS (
			INSERT INTO questions(title, type, status, content) VALUES ('Без эталона', 'gap_fill', 'active', 'Вопрос') RETURNING id
		) UPDATE test_questions SET question_id=invalid.id FROM invalid WHERE test_id=$1`, builderFirstItem + "question.data.answers", true},
		{"Question", `UPDATE questions SET data='{"schema_version":3}'
			WHERE id=(SELECT question_id FROM test_questions WHERE test_id=$1)`, builderFirstItem + "question.data.schema_version", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, _ := singleSnapshotTest(t, ctx, store, author)
			if _, err := store.pool.Exec(ctx, tc.query, card.ID); err != nil {
				t.Fatal(err)
			}
			expected := expectedSnapshot(card)
			var preliminary bool
			q := &expected.QuestionRevisions[0]
			err := store.pool.QueryRow(ctx, `SELECT t.revision, q.id::text, q.revision, t.can_publish
				FROM v_tests t JOIN test_questions i ON i.test_id=t.id JOIN questions q ON q.id=i.question_id
				WHERE t.id=$1`, card.ID).Scan(&expected.Revision, &q.QuestionID, &q.Revision, &preliminary)
			if err != nil || (tc.name == "Active" && !preliminary) {
				t.Fatalf("предварительная готовность %v: %v", preliminary, err)
			}
			got, err := store.previewSnapshot(ctx, card.ID, expected)
			var problem *testError
			if got != nil || !errors.As(err, &problem) || problem.Field != tc.field || problem.Message == "" ||
				(tc.question && problem.QuestionID != q.QuestionID) {
				t.Fatalf("ожидалась ошибка %s, получено %#v", tc.field, err)
			}
		})
	}
}

func testSnapshotRevisions(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	other := editor
	other.handler = builderHandler(store, pgAuthStore{store.pool})
	updated := *card
	updated.Name = "Автор изменил тест"
	updated = putBuilderCard(t, ctx, other, updated)
	if got, err := store.previewSnapshot(ctx, card.ID, expectedSnapshot(card)); got != nil || !errors.Is(err, errTestRevisionConflict) {
		t.Fatalf("принята прежняя редакция теста: %v", err)
	}

	expected := expectedSnapshot(&updated)
	for _, change := range []func(){
		func() { q.Content = ptr("Другая формулировка") },
		func() { q.DefaultPoints = "0.0001" },
		func() { q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1} },
	} {
		change()
		q = editor.save(t, ctx, q)
		got, err := store.previewSnapshot(ctx, card.ID, expected)
		var conflict *testConflict
		if got != nil || !errors.As(err, &conflict) || conflict.Code != "test_question_revision_conflict" ||
			!slices.Equal(conflict.ChangedQuestions, []changedTestQuestion{{q.ID, q.Title, q.Revision}}) {
			t.Fatalf("не обнаружено изменение вопроса: %#v", err)
		}
		expected.QuestionRevisions[0].Revision = q.Revision
		got, err = store.previewSnapshot(ctx, card.ID, expected)
		if q.Status == questionArchive {
			var problem *testError
			if got != nil || !errors.As(err, &problem) || problem.Field != builderFirstItem+"question.status" || problem.QuestionID != q.ID {
				t.Fatalf("ожидался отказ для архивного вопроса: %#v", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			item := got.Sections[0].Items[0]
			if got.Test.Revision != updated.Revision || *item.Question.Content != *q.Content || item.EffectivePoints != q.DefaultPoints {
				t.Fatal("правка вопроса не отражена в новом снимке")
			}
		}
	}
}

func testSnapshotLocks(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	for _, mode := range []testLockMode{testForShare, testForUpdate} {
		stop := errors.New("прервать операцию после получения снимка")
		err := store.withLockedTest(ctx, card.ID, mode, func(current *lockedTest) error {
			if _, err := current.snapshot(ctx, expectedSnapshot(card)); err != nil {
				return err
			}
			var login string
			if err := current.tx.QueryRow(ctx, "SELECT coalesce(current_setting('lms.actor_login', true), '')").Scan(&login); err != nil {
				return err
			}
			if mode == testForUpdate && login != author.login || mode == testForShare && login != "" {
				return fmt.Errorf("неверный автор операции %q", login)
			}
			// Другим соединением проверяем режим блокировки каждой строки,
			// пока операция с полученным снимком ещё не завершена.
			var free bool
			if err := store.pool.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", adminLock).Scan(&free); err != nil || !free {
				return fmt.Errorf("кадровая блокировка недоступна: %v", err)
			}
			for table, id := range map[string]string{
				"tests": card.ID, "test_sections": card.Sections[0].ID,
				"test_questions": card.Sections[0].Items[0].ID, "questions": q.ID,
			} {
				for _, lock := range []string{"SHARE", "UPDATE"} {
					_, err := store.pool.Exec(ctx, "SELECT id FROM "+table+" WHERE id=$1 FOR "+lock+" NOWAIT", id)
					if lock == "UPDATE" || table == "tests" && mode == testForUpdate {
						var dbErr *pgconn.PgError
						if !errors.As(err, &dbErr) || dbErr.Code != "55P03" {
							return fmt.Errorf("ожидалась блокировка %s FOR %s: %v", table, lock, err)
						}
					} else if err != nil {
						return err
					}
				}
			}
			if mode == testForUpdate {
				if _, err := current.tx.Exec(ctx, "UPDATE tests SET name='Откат' WHERE id=$1", card.ID); err != nil {
					return err
				}
			}
			return stop
		})
		if !errors.Is(err, stop) {
			t.Fatal(err)
		}
		if after, err := store.read(ctx, card.ID); err != nil || !reflect.DeepEqual(after, card) {
			t.Fatalf("изменились данные после отката: %v", err)
		}
		if _, err := store.pool.Exec(ctx, "SELECT id FROM tests WHERE id=$1 FOR UPDATE NOWAIT", card.ID); err != nil {
			t.Fatal("после отката осталась блокировка", err)
		}
	}
}

// Адаптер для blockedRequests. В ответ не попадают данные снимка.
func snapshotRequest(store pgTestStore, card *testCard) func(context.Context) *httptest.ResponseRecorder {
	expected := expectedSnapshot(card)
	return func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		if _, err := store.previewSnapshot(ctx, card.ID, expected); err != nil {
			writeTestError(w, err)
		} else {
			w.WriteHeader(204)
		}
		return w
	}
}

func testSnapshotPlacements(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	remove := blockedRequests(t, ctx, store.pool, "DELETE FROM test_questions WHERE test_id=$1",
		[]any{card.ID}, snapshotRequest(store, card))[0]
	checkQuestionHTTPError(t, remove, 409, "test_revision_conflict", "revision")
	empty, err := store.read(ctx, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	add := blockedRequests(t, ctx, store.pool, insertPlacement, []any{card.ID, empty.Sections[0].ID, q.ID, nil},
		snapshotRequest(store, empty))[0]
	checkQuestionHTTPError(t, add, 409, "test_revision_conflict", "revision")
}

func testSnapshotBank(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	result := blockedRequests(t, ctx, store.pool, "UPDATE questions SET default_points=5 WHERE id=$1",
		[]any{q.ID}, snapshotRequest(store, card))[0]
	checkQuestionHTTPError(t, result, 409, "test_question_revision_conflict", "question_revisions")
	q = editor.read(t, ctx, q.ID)
	if got := questionResult[testConflict](t, result, 409); !slices.Equal(got.ChangedQuestions,
		[]changedTestQuestion{{q.ID, q.Title, q.Revision}}) {
		t.Fatal("после ожидания блокировки получена устаревшая редакция", result.Body)
	}

	// Оба запроса ждут один вопрос. Банк, получив FOR UPDATE первым,
	// должен свободно прочесть уже заблокированное размещение FOR SHARE.
	card.Sections[0].Items[0].QuestionRevision = q.Revision
	q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1}
	body := questionBody(t, q.questionUpdateInput)
	archive := func(ctx context.Context) *httptest.ResponseRecorder {
		return editor.request(ctx, "PUT", q.path(), body)
	}
	results := blockedRequests(t, ctx, store.pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE",
		[]any{q.ID}, archive, snapshotRequest(store, card))
	if results[0].Code != 200 {
		slices.Reverse(results)
	}
	if saved := questionResult[savedQuestion](t, results[0], 200); saved.Status != questionArchive {
		t.Fatal("архивирование не завершилось")
	}
	// Снимок либо собран до архивирования, либо отклонён после него.
	if results[1].Code != 204 {
		checkQuestionHTTPError(t, results[1], 409, "test_question_revision_conflict", "question_revisions")
	}
}
