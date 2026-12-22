package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// В каждой паре с одинаковым lower(name) или lower(title) меньший UUID
// вставлен вторым. Разделы и вопросы также добавлены не в порядке выдачи.
const builderReadFixture = `
	SET LOCAL lms.actor_login = 'bank.author';
	INSERT INTO tests(id, name, status) VALUES
		('10000000-0000-4000-8000-000000000002', 'ALPHA', 'closed'),
		('10000000-0000-4000-8000-000000000003', 'Beta', 'draft'),
		('10000000-0000-4000-8000-000000000004', 'Zulu', 'archive');
	INSERT INTO tests(id, code, name, status, access_mode, passing_percent,
		time_limit_seconds, completion_period_days, result_validity_days, data)
	VALUES ('10000000-0000-4000-8000-000000000001', 'T%_\A', 'alpha', 'active', 'open',
		73.25, 90, 7, 365, '{"schema_version":1,"description":"Описание теста"}');

	INSERT INTO questions(id, code, title, type, status, content, default_points, data) VALUES
		('20000000-0000-4000-8000-000000000002', NULL, 'BASE', 'order', 'active', 'Текст задания', 2,
		 '{"schema_version":1}'),
		('20000000-0000-4000-8000-000000000001', 'Q%_\B', 'base', 'gap_fill', 'active', 'Формулировка', 3.4567,
		 '{"schema_version":1,"answers":[{"id":"` + answerID1 + `","text":"Скрытый эталон"}],
		   "grading":{"case_sensitive":true},"feedback":{"correct":"Скрытый отзыв"}}'),
		('20000000-0000-4000-8000-000000000003', 'Q3', 'Gamma', 'multiple_choice', 'active', 'Вопрос', 1,
		 '{"schema_version":1}');
	INSERT INTO questions(title, status) VALUES ('base', 'draft'), ('base', 'archive');

	SET LOCAL lms.actor_login = 'bank.editor';
	INSERT INTO test_sections(test_id, name, sort_order)
		SELECT id, 'Последний', 30 FROM tests WHERE name IN ('alpha', 'Beta');
	INSERT INTO test_sections(test_id, code, name, sort_order, selection_mode, selection_count,
		order_mode, passing_percent, time_limit_seconds, data)
		SELECT id, 'S1', 'Первый', 10, 'random', 1, 'random', 0, 60,
			'{"schema_version":1,"instructions":"Начало","navigation":{"allow_back":false}}'
		FROM tests WHERE name='alpha';
	INSERT INTO test_questions(test_id, section_id, question_id, sort_order, points, is_required, data)
		SELECT s.test_id, s.id, q.id, f.ord, f.points, f.required, f.data::jsonb
		FROM (VALUES
			(30, 'Gamma', 1, NULL, false, '{"schema_version":1}'),
			(10, 'BASE', 8, 0.0001, false, '{"schema_version":1}'),
			(10, 'base', 4, NULL, true, '{"schema_version":1,"extra":[9007199254740993]}')
		) f(section_order, title, ord, points, required, data)
		JOIN test_sections s ON s.sort_order=f.section_order
		JOIN tests t ON t.id=s.test_id AND t.name='alpha'
		JOIN questions q ON q.title=f.title AND q.status='active';

	INSERT INTO test_versions(test_id, version, source_revision, published_at, published_by, published_by_login, data)
		SELECT t.id, 1, t.revision, '2026-12-05 11:00:00+00', a.id, a.login,
			jsonb_build_object('schema_version', 1, 'snapshot', 'Закрытый снимок', 'sections', (
				SELECT jsonb_agg(jsonb_build_object('id', s.id, 'items', (
					SELECT jsonb_agg(jsonb_build_object('id', i.id, 'question_id', q.id,
						'question_revision', q.revision, 'data', q.data) ORDER BY i.sort_order)
					FROM test_questions i JOIN questions q ON q.id=i.question_id WHERE i.section_id=s.id
				)) ORDER BY s.sort_order)
				FROM test_sections s WHERE s.test_id=t.id
			))
		FROM tests t JOIN accounts a ON a.login='bank.author' WHERE t.name='alpha';
`

const (
	publishedTestID = "10000000-0000-4000-8000-000000000001"
	gapQuestionID   = "20000000-0000-4000-8000-000000000001"
)

func testPostgresTests(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, _ := questionAdmins(t, ctx, pool)
	admin.handler = builderHandler(pgTestStore{pool}, pgAuthStore{pool})
	if _, err := pool.Exec(ctx, builderReadFixture); err != nil {
		t.Fatal(err)
	}
	t.Run("Lists", func(t *testing.T) { testBuilderLists(t, ctx, admin) })
	t.Run("Card", func(t *testing.T) { testBuilderCard(t, ctx, admin) })
	t.Run("QuestionChanges", func(t *testing.T) { testBuilderQuestionChanges(t, ctx, pool, admin) })
	t.Run("StoredDocuments", func(t *testing.T) { testBuilderStoredDocuments(t, ctx, pool, admin) })
}

func testBuilderLists(t *testing.T, ctx context.Context, admin questionAdmin) {
	// Проверяем исходный JSON, чтобы неизвестные поля не пропали при разборе в Go.
	tests := admin.request(ctx, "GET", testsPath+"?limit=1", nil)
	checkQuestionResponse(t, tests, 200, `{"total":4,"items":[{
		"id":"`+publishedTestID+`","name":"alpha","code":"T%_\\A","status":"active",
		"sections_count":2,"questions_count":3,"selected_questions_count":2,
		"passing_percent":73.25,"published_version":1,"published_at":"2026-12-05T11:00:00Z"}]}`)
	options := admin.request(ctx, "GET", optionsPath+"?limit=1", nil)
	checkQuestionResponse(t, options, 200, `{"total":3,"items":[{
		"id":"`+gapQuestionID+`","title":"base","code":"Q%_\\B","type":"gap_fill",
		"status":"active","revision":1,"default_points":3.4567}]}`)

	check := func(path, q string, limit, offset, total int, want ...string) {
		t.Helper()
		query := fmt.Sprintf("%s?q=%s&limit=%d&offset=%d", path, url.QueryEscape(q), limit, offset)
		page := questionResult[testPage[struct{ Name, Title string }]](t, admin.request(ctx, "GET", query, nil), 200)
		var names []string
		for _, row := range page.Items {
			if path == optionsPath {
				names = append(names, row.Title)
			} else {
				names = append(names, row.Name)
			}
		}
		if page.Total != int64(total) || page.Items == nil || !slices.Equal(names, want) {
			t.Errorf("%s: получено %d %v, ожидалось %d %v", query, page.Total, names, total, want)
		}
	}
	check(testsPath, "", 50, 0, 4, "alpha", "ALPHA", "Beta", "Zulu")
	check(testsPath, "AlPhA", 1, 1, 2, "ALPHA")
	check(testsPath, "", 2, 5, 4)
	check(testsPath, "Закрытый", 50, 0, 1, "ALPHA")
	check(testsPath, "Черновик", 50, 0, 1, "Beta")
	check(testsPath, "Архивный", 50, 0, 1, "Zulu")
	for _, q := range []string{"t%", "Активный", "73.25", "73,25", "2026-12-05", "05.12.2026"} {
		check(testsPath, q, 50, 0, 1, "alpha")
	}
	check(optionsPath, "", 50, 0, 3, "base", "BASE", "Gamma")
	check(optionsPath, "BaSe", 1, 1, 2, "BASE")
	check(optionsPath, "base", 2, 2, 2)
	check(optionsPath, "Ранжирование", 50, 0, 1, "BASE")
	for _, q := range []string{"q%", "Текстовый ввод", "3,4567", "3.4567"} {
		check(optionsPath, q, 50, 0, 1, "base")
	}
	for _, q := range []string{"%", "_", `\`} {
		check(testsPath, q, 50, 0, 1, "alpha")
		check(optionsPath, q, 50, 0, 1, "base")
	}
	for _, path := range []string{testsPath, optionsPath} {
		for _, q := range []string{"Скрытый эталон", "Скрытый отзыв", "Закрытый снимок", "Формулировка",
			"case_sensitive", "grading", "schema_version", "true", gapQuestionID, publishedTestID} {
			check(path, q, 50, 0, 0)
		}
	}
}

func getBuilderCard(t *testing.T, ctx context.Context, admin questionAdmin, id string) testCard {
	t.Helper()
	w := admin.request(ctx, "GET", testsPath+"/"+id, nil)
	card := questionResult[testCard](t, w, 200)
	checkBuilderJSON(t, card, w.Body.String())
	for _, forbidden := range []string{"Скрытый эталон", "Скрытый отзыв", "Закрытый снимок",
		"Формулировка", `"answers"`, `"grading"`, `"case_sensitive"`, `"feedback"`} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Fatalf("в карточке найдено запрещённое значение %q", forbidden)
		}
	}
	return card
}

func testBuilderCard(t *testing.T, ctx context.Context, admin questionAdmin) {
	checkQuestionHTTPError(t, admin.request(ctx, "GET", builderCardPath, nil), 404, "test_not_found", "id")
	empty := getBuilderCard(t, ctx, admin, "10000000-0000-4000-8000-000000000002")
	if empty.Sections == nil || len(empty.Sections) != 0 || empty.PublishedAt != nil || empty.PublishedVersion != nil ||
		empty.CanPublish || !empty.HasUnpublishedChanges || empty.HasChangedQuestions || empty.PassingPercent != nil {
		t.Fatalf("тест без разделов: %+v", empty)
	}
	draft := getBuilderCard(t, ctx, admin, "10000000-0000-4000-8000-000000000003")
	if len(draft.Sections) != 1 || draft.Sections[0].Items == nil || len(draft.Sections[0].Items) != 0 ||
		draft.CanPublish || !draft.Data.Navigation.AllowSkip || !draft.Data.Display.ShowTimer {
		t.Fatalf("пустой раздел и настройки по умолчанию: %+v", draft)
	}

	c := getBuilderCard(t, ctx, admin, publishedTestID)
	if c.ID != publishedTestID || c.Name != "alpha" || c.Code == nil || *c.Code != `T%_\A` ||
		c.Status != "active" || c.AccessMode != "open" || c.PassingPercent == nil || *c.PassingPercent != "73.25" ||
		c.TimeLimitSeconds == nil || *c.TimeLimitSeconds != 90 || c.CompletionPeriodDays == nil || *c.CompletionPeriodDays != 7 ||
		c.ResultValidityDays == nil || *c.ResultValidityDays != 365 || c.Data.Description != "Описание теста" ||
		c.Revision != 6 || c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() || c.CreatedBy == nil || *c.CreatedBy != "bank.author" ||
		c.UpdatedBy == nil || *c.UpdatedBy != "bank.editor" {
		t.Fatalf("основные поля теста: %+v", c)
	}
	if c.PublishedVersion == nil || *c.PublishedVersion != 1 || c.PublishedAt == nil ||
		!c.PublishedAt.Equal(time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)) || !c.CanPublish ||
		c.HasUnpublishedChanges || c.HasChangedQuestions || c.ChangedQuestionsCount != 0 || c.HasArchivedQuestions ||
		c.SectionsCount != 2 || c.QuestionsCount != 3 || c.SelectedQuestionsCount != 2 || len(c.Sections) != 2 {
		t.Fatalf("показатели v_tests: %+v", c)
	}
	first, last := c.Sections[0], c.Sections[1]
	if first.Name != "Первый" || first.SortOrder != 10 || first.Code == nil || *first.Code != "S1" ||
		first.SelectionMode != "random" || first.SelectionCount == nil || *first.SelectionCount != 1 ||
		first.OrderMode != "random" || first.PassingPercent == nil || *first.PassingPercent != "0.00" ||
		first.TimeLimitSeconds == nil || *first.TimeLimitSeconds != 60 || first.Data.Instructions != "Начало" ||
		first.Data.Navigation.AllowBack == nil || *first.Data.Navigation.AllowBack || first.Data.Navigation.AllowSkip != nil ||
		len(first.Items) != 2 || last.Name != "Последний" || last.SortOrder != 30 || len(last.Items) != 1 ||
		last.Items[0].QuestionTitle != "Gamma" || last.SelectionCount != nil || last.PassingPercent != nil {
		t.Fatalf("разделы: %+v", c.Sections)
	}
	inherited, custom := first.Items[0], first.Items[1]
	if !questionUUID.MatchString(first.ID) || !questionUUID.MatchString(inherited.ID) ||
		inherited.QuestionID != gapQuestionID || inherited.SortOrder != 4 || !inherited.IsRequired ||
		inherited.QuestionCode == nil || *inherited.QuestionCode != `Q%_\B` || inherited.QuestionTitle != "base" ||
		inherited.QuestionType != questionGapFill || inherited.QuestionStatus != questionActive ||
		inherited.QuestionRevision != 1 || inherited.DefaultPoints != "3.4567" || inherited.Points != nil ||
		inherited.EffectivePoints != "3.4567" || inherited.PointsSource != "question" {
		t.Fatalf("наследуемые баллы: %s", builderJSON(t, inherited))
	}
	checkBuilderJSON(t, inherited.Data, `{"schema_version":1,"extra":[9007199254740993]}`)
	if custom.SortOrder != 8 || custom.IsRequired || custom.QuestionCode != nil || custom.QuestionTitle != "BASE" ||
		custom.DefaultPoints != "2.0000" || custom.Points == nil || *custom.Points != "0.0001" ||
		custom.EffectivePoints != "0.0001" || custom.PointsSource != "test" {
		t.Fatalf("индивидуальные баллы: %s", builderJSON(t, custom))
	}
}

// После чтения v_tests, до выборки разделов и размещений, меняем вопрос
// через другое соединение. Синхронизация по завершению SQL исключает гонку
// между проверкой и обновлением без задержек по времени.
type afterTestHeader struct {
	update func()
}

func (h *afterTestHeader) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if data.SQL == testCardSQL {
		return context.WithValue(ctx, h, true)
	}
	return ctx
}

func (h *afterTestHeader) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if ctx.Value(h) == true && data.Err == nil {
		h.update()
	}
}

func testBuilderQuestionChanges(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = &afterTestHeader{update: func() {
		_, err := pool.Exec(ctx, `UPDATE questions SET title='Обновлённый', default_points=6.7891 WHERE id=$1`, gapQuestionID)
		if err != nil {
			t.Fatal(err)
		}
	}}
	reader, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	concurrent := admin
	concurrent.handler = builderHandler(pgTestStore{reader}, pgAuthStore{pool})
	before := getBuilderCard(t, ctx, concurrent, publishedTestID)
	old := before.Sections[0].Items[0]
	if before.HasChangedQuestions || old.QuestionRevision != 1 || old.QuestionTitle != "base" || old.EffectivePoints != "3.4567" {
		t.Fatalf("в одном ответе смешаны разные снимки: %s", builderJSON(t, before))
	}
	after := getBuilderCard(t, ctx, admin, publishedTestID)
	changed := after.Sections[0].Items[0]
	if after.Revision != before.Revision || after.HasUnpublishedChanges || !after.CanPublish ||
		!after.HasChangedQuestions || after.ChangedQuestionsCount != 1 || after.HasArchivedQuestions ||
		changed.ID != old.ID || changed.QuestionRevision != 2 || changed.QuestionTitle != "Обновлённый" ||
		changed.DefaultPoints != "6.7891" || changed.EffectivePoints != "6.7891" || changed.Points != nil {
		t.Fatalf("изменение вопроса после публикации: %s", builderJSON(t, after))
	}
	customID := before.Sections[0].Items[1].QuestionID
	if _, err := pool.Exec(ctx, `UPDATE questions SET status='archive', default_points=10 WHERE id=$1`, customID); err != nil {
		t.Fatal(err)
	}
	archived := getBuilderCard(t, ctx, admin, publishedTestID)
	custom := archived.Sections[0].Items[1]
	if archived.Revision != before.Revision || archived.HasUnpublishedChanges || archived.CanPublish ||
		!archived.HasArchivedQuestions || archived.ChangedQuestionsCount != 2 || custom.QuestionStatus != questionArchive ||
		custom.DefaultPoints != "10.0000" || custom.EffectivePoints != "0.0001" || custom.PointsSource != "test" {
		t.Fatalf("архивация вопроса с индивидуальными баллами: %s", builderJSON(t, archived))
	}
	if _, err := pool.Exec(ctx, `UPDATE questions SET status='draft' WHERE id=$1`, custom.QuestionID); err != nil {
		t.Fatal(err)
	}
	draft := getBuilderCard(t, ctx, admin, publishedTestID)
	if draft.CanPublish || draft.HasArchivedQuestions || draft.Sections[0].Items[1].QuestionStatus != questionDraft {
		t.Fatalf("вопрос переведён в черновик: %s", builderJSON(t, draft))
	}
	options := admin.request(ctx, "GET", optionsPath+"?q="+url.QueryEscape("Обновлённый"), nil)
	checkQuestionResponse(t, options, 200, `{"total":1,"items":[{
		"id":"`+gapQuestionID+`","title":"Обновлённый","code":"Q%_\\B","type":"gap_fill",
		"status":"active","revision":2,"default_points":6.7891}]}`)
}

func testBuilderStoredDocuments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	for _, tc := range []struct{ table, where, data, field, code string }{
		{"test_questions", "test_id=$1 AND sort_order=8", `{"schema_version":2}`,
			"sections[0].items[1].data.schema_version", "test_unsupported_schema_version"},
		{"test_sections", "test_id=$1 AND sort_order=10", `{"schema_version":1,"navigation":{"allow_back":0}}`,
			"sections[0].data.navigation.allow_back", "test_validation_failed"},
		{"tests", "id=$1", `{"schema_version":3}`,
			"data.schema_version", "test_unsupported_schema_version"},
	} {
		t.Run(tc.table, func(t *testing.T) {
			var original string
			selectData := "SELECT data::text FROM " + tc.table + " WHERE " + tc.where
			if err := pool.QueryRow(ctx, selectData, publishedTestID).Scan(&original); err != nil {
				t.Fatal(err)
			}
			update := "UPDATE " + tc.table + " SET data=$2 WHERE " + tc.where
			if _, err := pool.Exec(ctx, update, publishedTestID, tc.data); err != nil {
				t.Fatal(err)
			}
			w := admin.request(ctx, "GET", testsPath+"/"+publishedTestID, nil)
			tag, err := pool.Exec(ctx, update+" AND data=$3", publishedTestID, original, tc.data)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("исходный документ изменился при чтении: %v, %v", tag, err)
			}
			problem := questionResult[testError](t, w, 400)
			checkTestProblem(t, &problem, tc.code, tc.field)
		})
	}
}
