package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func versionAdmins(t *testing.T, ctx context.Context, store pgTestStore) (questionAdmin, questionAdmin) {
	t.Helper()
	pool := store.pool
	author, editor := questionAdmins(t, ctx, pool)
	a := &authService{store: pgAuthStore{pool}, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerQuestions(mux, a, pgQuestionStore{pool})
	registerTests(mux, a, store)
	registerTestPublish(mux, a, store)
	registerTestVersions(mux, a, store)
	author.handler, editor.handler = a.csrf(mux), a.csrf(mux)
	return author, editor
}

func testPostgresVersions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, editor := versionAdmins(t, ctx, store)
	t.Run("History", func(t *testing.T) { testVersionHistory(t, ctx, store, author, editor) })
	t.Run("HistoryV3", func(t *testing.T) { testVersionHistoryV3(t, ctx, store, author, editor) })
	t.Run("Damaged", func(t *testing.T) { testDamagedVersions(t, ctx, store, author) })
}

func testVersionHistoryV3(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	q.Data = json.RawMessage(gapDocumentV2)
	q = editor.save(t, ctx, q)
	published := extendSnapshotCard(t, ctx, author, *card)
	first := publishForRestore(t, ctx, author, &published, card.ID)

	current := getBuilderCard(t, ctx, editor, card.ID)
	current.Data.Attempts.Limit = 9
	current.Data.Navigation.ShowQuestionMap = nil
	current.Data.PassingMode, current.PassingPoints = "none", nil
	current.Sections[0].Items[0].MaxAnswerAttempts = nil
	updated := putBuilderCard(t, ctx, editor, current)
	q.Data = json.RawMessage(strings.Replace(gapDocumentV2, `"max_attempts":73`, `"max_attempts":2`, 1))
	editor.save(t, ctx, q)

	checkVersionPrivacy(t, ctx, editor, card.ID, "1")
	w := editor.request(ctx, "GET", testsPath+"/"+card.ID+"/versions/1", nil)
	got := questionResult[testVersionDetails](t, w, 200)
	checkBuilderJSON(t, got, w.Body.String())
	if got.testPublication != first || !reflect.DeepEqual(got.Settings, published.Data) ||
		!reflect.DeepEqual(got.Sections[0].Settings, published.Sections[0].Data) {
		t.Fatal("в историю попали текущие настройки конструктора")
	}
	for _, field := range []string{`"passing_points":9.8765`, `"passing_points":0.0000`, `"max_answer_attempts":5`,
		`"default_max_answer_attempts":73`, `"effective_max_answer_attempts":5`} {
		if !strings.Contains(w.Body.String(), field) {
			t.Errorf("в исторической карточке нет %s", field)
		}
	}
	if getBuilderCard(t, ctx, editor, card.ID).Revision != updated.Revision {
		t.Fatal("просмотр публикации изменил конструктор")
	}
}

func checkVersionPrivacy(t *testing.T, ctx context.Context, admin questionAdmin, id, version string) {
	t.Helper()
	path := testsPath + "/" + id
	for _, url := range []string{path, path + "/versions", path + "/versions/" + version} {
		w := admin.request(ctx, "GET", url, nil)
		if w.Code != 200 {
			t.Fatalf("GET %s: HTTP %d", url, w.Code)
		}
		for _, hidden := range []string{`"answers"`, `"operator"`, `"upper_bound"`, `"tolerance"`, `"grading"`,
			`"hint"`, `"max_attempts"`, `"feedback"`, `"explanation"`, `"comment"`, "Учебник", "оглавлением", "предисловии", "999999999.999999"} {
			if strings.Contains(w.Body.String(), hidden) {
				t.Fatalf("GET %s раскрывает данные вопроса: %s", url, hidden)
			}
		}
	}
}

func testVersionHistory(t *testing.T, ctx context.Context, store pgTestStore, author, editor questionAdmin) {
	card, q := singleSnapshotTest(t, ctx, store, author)
	path := testsPath + "/" + card.ID + "/versions"
	history := func(query string) testVersionPage {
		t.Helper()
		w := editor.request(ctx, "GET", path+query, nil)
		page := questionResult[testVersionPage](t, w, 200)
		checkBuilderJSON(t, page, w.Body.String())
		return page
	}
	details := func(number string) testVersionDetails {
		t.Helper()
		w := editor.request(ctx, "GET", path+"/"+number, nil)
		version := questionResult[testVersionDetails](t, w, 200)
		checkBuilderJSON(t, version, w.Body.String())
		return version
	}

	checkQuestionHTTPError(t, author.request(ctx, "GET", testsPath+"/"+snapshotTestID+"/versions", nil),
		404, "test_not_found", "id")
	empty := history("")
	if empty.Items == nil || len(empty.Items) != 0 || empty.Total != 0 || empty.PublishedVersion != nil ||
		empty.PublishedAt != nil || !empty.HasUnpublishedChanges || empty.HasChangedQuestions || !empty.CanPublish {
		t.Fatalf("история до первой публикации: %+v", empty)
	}

	first := questionResult[testPublication](t, publicationRequest(t, author, card.ID, answerID1,
		testPublishInput{snapshotRevisions: expectedSnapshot(card)})(ctx), 201)
	var initialDocument json.RawMessage
	if err := store.pool.QueryRow(ctx, "SELECT data FROM test_versions WHERE id=$1", first.ID).Scan(&initialDocument); err != nil {
		t.Fatal(err)
	}
	page := history("?limit=1&offset=0")
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].testPublication != first ||
		!page.Items[0].IsLatest || page.Items[0].RestoredFromVersion != nil || *page.PublishedVersion != 1 ||
		!page.PublishedAt.Equal(first.PublishedAt) || page.HasUnpublishedChanges || page.HasChangedQuestions ||
		page.ChangedQuestionsCount != 0 || page.HasArchivedQuestions {
		t.Fatalf("неверные метаданные первой публикации: %+v", page)
	}
	original := details("1")
	item := original.Sections[0].Items[0]
	if original.testVersionInfo != page.Items[0] || original.Name != card.Name ||
		item.QuestionID != q.ID || item.QuestionRevision != q.Revision || *item.QuestionContent != *q.Content ||
		item.EffectivePoints != q.DefaultPoints || item.PointsSource != "question" {
		t.Fatalf("неверные сведения первой версии: %+v", original)
	}

	q.Content, q.DefaultPoints = ptr("Обновлённое задание"), "18.1250"
	q.Data = json.RawMessage(gapDocumentV2)
	q = editor.save(t, ctx, q)
	page = history("")
	if page.HasUnpublishedChanges || !page.HasChangedQuestions || page.ChangedQuestionsCount != 1 ||
		!reflect.DeepEqual(details("1"), original) {
		t.Fatal("правка банка изменила исторический снимок или признак изменения конструктора")
	}
	current := getBuilderCard(t, ctx, editor, card.ID)
	second := questionResult[testPublication](t, publicationRequest(t, editor, card.ID, answerID2,
		testPublishInput{snapshotRevisions: expectedSnapshot(&current), ExpectedPublishedVersion: &first.Version})(ctx), 201)
	current.Name = "Новая редакция конструктора"
	current = putBuilderCard(t, ctx, editor, current)
	page = history("")
	if !page.HasUnpublishedChanges || page.HasChangedQuestions || page.ChangedQuestionsCount != 0 {
		t.Fatalf("изменения конструктора и банка не разделены: %+v", page)
	}
	checkVersionPrivacy(t, ctx, editor, card.ID, "2")
	updated := details("2")
	newItem := updated.Sections[0].Items[0]
	if newItem.DefaultMaxAnswerAttempts == nil || *newItem.DefaultMaxAnswerAttempts != 73 {
		t.Fatal("не восстановлен лимит банка из публикации 2/2")
	}
	if !updated.IsLatest || updated.testPublication != second || updated.Name != original.Name ||
		newItem.QuestionRevision != q.Revision || *newItem.QuestionContent != *q.Content || newItem.EffectivePoints != q.DefaultPoints {
		t.Fatalf("потеряны зафиксированные данные второй версии: %+v", updated)
	}
	original.IsLatest = false
	if !reflect.DeepEqual(details("1"), original) {
		t.Fatal("новая публикация и правки изменили содержимое первой версии")
	}

	q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1}
	editor.save(t, ctx, q)
	// Восстановленная версия с более ранней датой и сохранённым логином.
	// Последнюю определяем по номеру, автора читаем из самой публикации.
	var restoredID string
	err := store.pool.QueryRow(ctx, `INSERT INTO test_versions
		(test_id, version, source_revision, restored_from_version_id, published_at, published_by, published_by_login, data)
		SELECT test_id, 3, source_revision, id, published_at - interval '1 day', published_by, 'old.login', data
		FROM test_versions WHERE id=$1 RETURNING id::text`, first.ID).Scan(&restoredID)
	if err != nil {
		t.Fatal(err)
	}
	page = history("?limit=2")
	if page.Total != 3 || len(page.Items) != 2 || *page.PublishedVersion != 3 ||
		!page.HasUnpublishedChanges || !page.HasChangedQuestions || page.ChangedQuestionsCount != 1 ||
		!page.HasArchivedQuestions || page.CanPublish || page.Items[1].testPublication != second || page.Items[1].IsLatest {
		t.Fatalf("неверный порядок или состояние истории: %+v", page)
	}
	last := page.Items[0]
	if !last.IsLatest || last.Version != 3 || last.ID != restoredID || *last.RestoredFromVersionID != first.ID ||
		*last.RestoredFromVersion != 1 || last.PublishedByLogin != "old.login" || last.PublishedBy != first.PublishedBy ||
		!last.PublishedAt.Equal(*page.PublishedAt) || last.SourceRevision != first.SourceRevision {
		t.Fatalf("неверный источник восстановления: %+v", last)
	}
	restored := details("3")
	original.testVersionInfo = last
	if !reflect.DeepEqual(restored, original) || getBuilderCard(t, ctx, author, card.ID).Revision != current.Revision {
		t.Fatal("исторические сведения не совпали с источником либо изменилась редакция теста")
	}
	tail := history("?limit=2&offset=2")
	if tail.Total != 3 || len(tail.Items) != 1 || tail.Items[0].testPublication != first ||
		tail.Items[0].IsLatest || *tail.PublishedVersion != 3 {
		t.Fatalf("неверная последняя страница истории: %+v", tail)
	}
	past := history("?offset=3")
	if past.Total != 3 || past.Items == nil || len(past.Items) != 0 || *past.PublishedVersion != 3 {
		t.Fatalf("потеряна сводка за последней страницей: %+v", past)
	}
	other, _ := singleSnapshotTest(t, ctx, store, author)
	checkQuestionHTTPError(t, author.request(ctx, "GET", testsPath+"/"+other.ID+"/versions/1", nil),
		404, "test_version_not_found", "version")
	checkPublicationCount(t, ctx, store.pool, card.ID, 3)
	// Сверяем и скрытую часть снимка, включая эталон до правки банка.
	var unchanged []int32
	err = store.pool.QueryRow(ctx, `SELECT array_agg(version ORDER BY version)
		FROM test_versions WHERE test_id=$1 AND data=$2::jsonb`, card.ID, initialDocument).Scan(&unchanged)
	if err != nil || !slices.Equal(unchanged, []int32{1, 3}) {
		t.Fatalf("первоначальный снимок ожидался в версиях 1 и 3, получены %v: %v", unchanged, err)
	}
}

// В БД проверяется только базовая форма JSONB. Чтение и восстановление
// должны одинаково отклонять повреждённые или неподдерживаемые снимки.
func insertDamagedVersions(t *testing.T, ctx context.Context, pool *pgxpool.Pool, first testPublication) []string {
	t.Helper()
	_, err := pool.Exec(ctx, `INSERT INTO test_versions
		(test_id, version, source_revision, published_by, published_by_login, data)
		SELECT test_id, broken.version, source_revision, published_by, published_by_login, broken.data
		FROM test_versions p CROSS JOIN LATERAL (VALUES
			(2, jsonb_set(p.data, '{schema_version}', '4')),
			(3, jsonb_set(p.data, '{grading_engine_version}', '3')),
			(4, jsonb_set(p.data, '{test,id}', to_jsonb(gen_random_uuid()))),
			(5, jsonb_set(p.data, '{test,revision}', to_jsonb(p.source_revision+1))),
			(6, jsonb_set(p.data, '{sections,0,items,0,question,data,Секрет}', 'true')),
			(7, '{"schema_version":1,"sections":42}'::jsonb),
			(8, jsonb_set(p.data, '{grading_engine_version}', '"1"')),
			(9, p.data || '{"schema_version":2,"grading_engine_version":2}'::jsonb),
			(10, jsonb_set(p.data || '{"schema_version":2,"grading_engine_version":2}'::jsonb,
				'{sections,0,items,0,question,data}', $2::jsonb #- '{answers,0,operator}'))
		) broken(version, data) WHERE p.id=$1`, first.ID, gapDocumentV2)
	if err != nil {
		t.Fatal(err)
	}
	return []string{"test_unsupported_schema_version", "test_unsupported_grading_engine_version",
		"test_snapshot_invalid", "test_snapshot_invalid", "test_snapshot_invalid", "test_snapshot_invalid",
		"test_snapshot_invalid", "test_snapshot_invalid", "test_snapshot_invalid"}
}

func testDamagedVersions(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	first := questionResult[testPublication](t, publicationRequest(t, author, card.ID, answerID2,
		testPublishInput{snapshotRevisions: expectedSnapshot(card)})(ctx), 201)
	path := testsPath + "/" + card.ID + "/versions"
	before := questionResult[testVersionDetails](t, author.request(ctx, "GET", path+"/1", nil), 200)
	codes := insertDamagedVersions(t, ctx, store.pool, first)
	for i, code := range codes {
		w := author.request(ctx, "GET", fmt.Sprintf("%s/%d", path, i+2), nil)
		checkQuestionHTTPError(t, w, 400, code, "version")
		if strings.Contains(w.Body.String(), "Секрет") || strings.Contains(w.Body.String(), "Эталон") {
			t.Fatalf("ошибка раскрывает содержимое снимка: %s", w.Body)
		}
	}
	w := author.request(ctx, "GET", path, nil)
	page := questionResult[testVersionPage](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if page.Total != int64(len(codes)+1) || len(page.Items) != len(codes)+1 || !page.Items[0].IsLatest || page.Items[len(codes)].ID != first.ID {
		t.Fatalf("повреждённая версия помешала чтению истории: %s", w.Body)
	}
	before.IsLatest = false
	after := questionResult[testVersionDetails](t, author.request(ctx, "GET", path+"/1", nil), 200)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("повреждённые версии повлияли на чтение первой")
	}
}
