package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
	admin, editor := questionAdmins(t, ctx, pool)
	bank := editor
	admin.handler = builderHandler(pgTestStore{pool}, pgAuthStore{pool})
	editor.handler = admin.handler
	if _, err := pool.Exec(ctx, builderReadFixture); err != nil {
		t.Fatal(err)
	}
	t.Run("Lists", func(t *testing.T) { testBuilderLists(t, ctx, admin) })
	t.Run("ExtendedList", func(t *testing.T) { testBuilderExtendedList(t, ctx, admin) })
	t.Run("Card", func(t *testing.T) { testBuilderCard(t, ctx, admin) })
	t.Run("QuestionChanges", func(t *testing.T) { testBuilderQuestionChanges(t, ctx, pool, admin) })
	t.Run("StoredDocuments", func(t *testing.T) { testBuilderStoredDocuments(t, ctx, pool, admin) })
	t.Run("CreateSimple", func(t *testing.T) { testBuilderCreateSimple(t, ctx, pool, admin, editor) })
	t.Run("CreateRetry", func(t *testing.T) { testBuilderCreateRetry(t, ctx, pool, admin) })
	t.Run("CreateRollback", func(t *testing.T) { testBuilderCreateRollback(t, ctx, pool, admin) })
	t.Run("CreateConcurrentIDs", func(t *testing.T) { testBuilderConcurrentIDs(t, ctx, pool, admin, editor) })
	t.Run("Structure", func(t *testing.T) { testBuilderStructure(t, ctx, pool, editor) })
	t.Run("Update", func(t *testing.T) { testBuilderUpdate(t, ctx, pool, admin, editor) })
	t.Run("ConcurrentEditors", func(t *testing.T) { testBuilderEditors(t, ctx, pool, admin, editor) })
	t.Run("ConcurrentPlacements", func(t *testing.T) { testBuilderPlacements(t, ctx, pool, admin, bank) })
	t.Run("ConcurrentReplacements", func(t *testing.T) { testBuilderReplacements(t, ctx, pool, admin, editor, bank) })
	t.Run("Extended", func(t *testing.T) { testBuilderExtended(t, ctx, admin, editor, bank) })
	t.Run("OptionLimits", func(t *testing.T) { testBuilderOptionLimits(t, ctx, pool, admin) })
	t.Run("Published", func(t *testing.T) { testBuilderPublished(t, ctx, pool, admin) })
}

func testBuilderLists(t *testing.T, ctx context.Context, admin questionAdmin) {
	// Проверяем исходный JSON, чтобы неизвестные поля не пропали при разборе в Go.
	tests := admin.request(ctx, "GET", testsPath+"?limit=1", nil)
	checkQuestionResponse(t, tests, 200, `{"total":4,"items":[{
		"id":"`+publishedTestID+`","name":"alpha","code":"T%_\\A","status":"active",
		"sections_count":2,"questions_count":3,"selected_questions_count":2,
		"passing_mode":"percent","passing_percent":73.25,"passing_points":null,"published_version":1,"published_at":"2026-12-05T11:00:00Z"}]}`)
	options := admin.request(ctx, "GET", optionsPath+"?limit=1", nil)
	checkQuestionResponse(t, options, 200, `{"total":3,"items":[{
		"id":"`+gapQuestionID+`","title":"base","code":"Q%_\\B","type":"gap_fill",
		"status":"active","revision":1,"default_points":3.4567,"default_max_answer_attempts":1}]}`)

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
	check(testsPath, "Не задан", 50, 0, 3, "ALPHA", "Beta", "Zulu")
	check(testsPath, "Без общего порога", 50, 0, 0)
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
		"Формулировка", `"answers"`, `"grading"`, `"case_sensitive"`, `"feedback"`,
		`"operator"`, `"hint"`, `"comment"`, "Учебник", "оглавлением", "предисловии"} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Fatalf("в карточке найдено запрещённое значение %q", forbidden)
		}
	}
	return card
}

// Формируем тело заранее, до запуска конкурирующих запросов. Из ответа
// переносим только редактируемые данные и ожидаемую редакцию теста.
func builderEdit(t *testing.T, admin questionAdmin, card testCard) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	body := builderJSON(t, struct {
		testInput
		Revision int64 `json:"revision"`
	}{testCreationFields(card.testInput), card.Revision})
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return admin.request(ctx, "PUT", testsPath+"/"+card.ID, body)
	}
}

func putBuilderCard(t *testing.T, ctx context.Context, admin questionAdmin, card testCard) testCard {
	t.Helper()
	w := builderEdit(t, admin, card)(ctx)
	saved := questionResult[testCard](t, w, 200)
	checkBuilderJSON(t, saved, w.Body.String())
	if !reflect.DeepEqual(saved, getBuilderCard(t, ctx, admin, card.ID)) {
		t.Fatalf("ответ PUT отличается от повторно открытой карточки: %s", w.Body)
	}
	return saved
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
	if !reflect.DeepEqual(putBuilderCard(t, ctx, admin, before), after) {
		t.Fatal("PUT без изменений должен вернуть актуальные наследуемые баллы без записи теста")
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
	if !reflect.DeepEqual(putBuilderCard(t, ctx, admin, before), archived) ||
		len(archived.Warnings) != 1 || archived.Warnings[0].Field != "sections[0].items[1].question_id" {
		t.Fatal("PUT должен сохранить свои баллы и предупредить об архивном вопросе")
	}
	if _, err := pool.Exec(ctx, `UPDATE questions SET status='draft' WHERE id=$1`, custom.QuestionID); err != nil {
		t.Fatal(err)
	}
	draft := getBuilderCard(t, ctx, admin, publishedTestID)
	if draft.CanPublish || draft.HasArchivedQuestions || draft.Sections[0].Items[1].QuestionStatus != questionDraft {
		t.Fatalf("вопрос переведён в черновик: %s", builderJSON(t, draft))
	}
	if !reflect.DeepEqual(putBuilderCard(t, ctx, admin, before), draft) ||
		len(draft.Warnings) != 1 || draft.Warnings[0].Message == "" {
		t.Fatal("нет предупреждения о вопросе в черновике")
	}
	options := admin.request(ctx, "GET", optionsPath+"?q="+url.QueryEscape("Обновлённый"), nil)
	checkQuestionResponse(t, options, 200, `{"total":1,"items":[{
		"id":"`+gapQuestionID+`","title":"Обновлённый","code":"Q%_\\B","type":"gap_fill",
		"status":"active","revision":2,"default_points":6.7891,"default_max_answer_attempts":1}]}`)
}

func testBuilderStoredDocuments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	for _, tc := range []struct{ table, where, data, field, code string }{
		{"test_questions", "test_id=$1 AND sort_order=8", `{"schema_version":2}`,
			"sections[0].items[1].data.schema_version", "test_unsupported_schema_version"},
		{"test_sections", "test_id=$1 AND sort_order=10", `{"schema_version":1,"navigation":{"allow_back":0}}`,
			"sections[0].data.navigation.allow_back", "test_validation_failed"},
		{"test_sections", "test_id=$1 AND sort_order=10", `{"schema_version":2,"passing_mode":"percent"}`,
			"sections[0].data.schema_version", "test_validation_failed"},
		{"tests", "id=$1", `{"schema_version":2,"passing_mode":"none"}`,
			"passing_percent", "test_validation_failed"},
		{"tests", "id=$1", `{"schema_version":3}`,
			"data.schema_version", "test_unsupported_schema_version"},
	} {
		t.Run(tc.table, func(t *testing.T) {
			card := getBuilderCard(t, ctx, admin, publishedTestID)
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
			if err := pool.QueryRow(ctx, "SELECT revision FROM tests WHERE id=$1", card.ID).Scan(&card.Revision); err != nil {
				t.Fatal(err)
			}
			// Даже удаляемый документ обязан пройти проверку до изменения теста.
			card.Name, card.Sections = "Не записывать", card.Sections[1:]
			checkQuestionHTTPError(t, builderEdit(t, admin, card)(ctx), 400, tc.code, tc.field)
			tag, err := pool.Exec(ctx, update+" AND data=$3", publishedTestID, original, tc.data)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("исходный документ изменился при чтении: %v, %v", tag, err)
			}
			problem := questionResult[testError](t, w, 400)
			checkTestProblem(t, &problem, tc.code, tc.field)
		})
	}
	for _, tc := range []struct{ table, column, where, field string }{
		{"test_questions", "max_answer_attempts", "sort_order=8", "sections[0].items[1].max_answer_attempts"},
		{"test_sections", "passing_points", "sort_order=30", "sections[1].passing_points"},
	} {
		t.Run(tc.column, func(t *testing.T) {
			card := getBuilderCard(t, ctx, admin, publishedTestID)
			update := "UPDATE " + tc.table + " SET " + tc.column + "=$2 WHERE test_id=$1 AND " + tc.where
			if _, err := pool.Exec(ctx, update, card.ID, 5); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, "SELECT revision FROM tests WHERE id=$1", card.ID).Scan(&card.Revision); err != nil {
				t.Fatal(err)
			}
			card.Name = "Не записывать"
			checkQuestionHTTPError(t, admin.request(ctx, "GET", testsPath+"/"+card.ID, nil), 400, "test_validation_failed", tc.field)
			checkQuestionHTTPError(t, builderEdit(t, admin, card)(ctx), 400, "test_validation_failed", tc.field)
			tag, err := pool.Exec(ctx, update+" AND "+tc.column+"=5", card.ID, nil)
			if err != nil || tag.RowsAffected() != 1 {
				t.Fatalf("изменилось значение %s при отклонённом PUT: %v, %v", tc.column, tag, err)
			}
		})
	}
}

func checkTestCreationConflict(t *testing.T, w *httptest.ResponseRecorder, id string) {
	t.Helper()
	conflict := questionResult[testConflict](t, w, 409)
	if conflict.Code != "test_creation_conflict" || conflict.ID != id || conflict.Message == "" {
		t.Fatalf("конфликт повторного POST: %s", w.Body)
	}
}

func testBuilderCreateSimple(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, editor questionAdmin) {
	post := func(a questionAdmin, key, body string) *httptest.ResponseRecorder {
		return a.requestWithKey(ctx, "POST", testsPath, []byte(body), key)
	}
	first := questionResult[testCard](t, post(admin, answerID1, simpleTestBody), 201)
	if !questionUUID.MatchString(first.ID) || first.ID == answerID1 || first.Status != "draft" ||
		first.AccessMode != "assigned" || first.PassingPercent != nil || first.TimeLimitSeconds != nil ||
		first.CompletionPeriodDays != nil || first.ResultValidityDays != nil || first.Revision != 2 ||
		first.PublishedAt != nil || first.PublishedVersion != nil || first.CanPublish ||
		first.CreatedBy == nil || *first.CreatedBy != admin.login || first.UpdatedBy == nil || *first.UpdatedBy != admin.login ||
		first.CreatedAt.IsZero() || !first.CreatedAt.Equal(first.UpdatedAt) || !reflect.DeepEqual(first.Data, defaultTestData()) ||
		len(first.Sections) != 1 || first.SectionsCount != 1 || first.QuestionsCount != 0 {
		t.Fatalf("простой тест: %s", builderJSON(t, first))
	}
	s := first.Sections[0]
	if !questionUUID.MatchString(s.ID) || s.Name != "Основной" || s.SortOrder != 1 || s.SelectionMode != "all" ||
		s.OrderMode != "sequential" || s.Data.SchemaVersion != 1 || s.Items == nil || len(s.Items) != 0 {
		t.Fatalf("раздел по умолчанию: %+v", s)
	}
	var actorID string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM accounts WHERE login=$1", admin.login).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if first.ID != creationID("tests", actorID, answerID1).String() ||
		first.ID == creationID("questions", actorID, answerID1).String() {
		t.Fatal("у тестов должно быть своё пространство UUID операций создания")
	}

	// Ответ потерян. Запрос с явными начальными значениями, в том числе
	// со сгенерированным разделом, должен вернуть ту же самую карточку.
	for _, body := range []string{
		simpleTestBody, `{"name":"Новый тест","sections":[],"status":"draft","access_mode":"assigned","data":{"schema_version":1}}`,
		string(builderJSON(t, first.testInput)),
	} {
		retry := questionResult[testCard](t, post(admin, strings.ToUpper(answerID1), body), 201)
		if !reflect.DeepEqual(first, retry) {
			t.Fatalf("повтор создания изменил карточку: %s", builderJSON(t, retry))
		}
	}
	different := strings.Replace(string(builderJSON(t, first.testInput)), s.ID, answerID2, 1)
	checkTestCreationConflict(t, post(admin, answerID1, different), first.ID)
	ids := map[string]bool{first.ID: true, s.ID: true}
	var other testCard
	for _, req := range []struct {
		who questionAdmin
		key string
	}{{editor, answerID1}, {admin, answerID2}, {admin, ""}, {admin, ""}} {
		card := questionResult[testCard](t, post(req.who, req.key, simpleTestBody), 201)
		if ids[card.ID] || ids[card.Sections[0].ID] || card.CreatedBy == nil || *card.CreatedBy != req.who.login {
			t.Fatalf("разные авторы, ключи или POST без ключа: %s", builderJSON(t, card))
		}
		ids[card.ID], ids[card.Sections[0].ID] = true, true
		if req.key == answerID2 {
			other = card
		}
	}

	// Даже при совпадении всех полей новая редакция исключает повтор.
	if _, err := pool.Exec(ctx, "UPDATE tests SET name=name WHERE id=$1", first.ID); err != nil {
		t.Fatal(err)
	}
	checkTestCreationConflict(t, post(admin, answerID1, simpleTestBody), first.ID)
	updated := getBuilderCard(t, ctx, admin, first.ID)
	if updated.Revision != 3 || updated.UpdatedBy != nil || updated.Name != first.Name {
		t.Fatalf("повтор записал изменения или автор остался в соединении: %+v", updated)
	}

	// После добавления раздела формула начальной редакции всё ещё выполняется.
	if _, err := pool.Exec(ctx, `INSERT INTO test_sections(test_id, name, sort_order)
		VALUES ($1, 'Новый раздел', 2)`, other.ID); err != nil {
		t.Fatal(err)
	}
	extended := getBuilderCard(t, ctx, admin, other.ID)
	if extended.Revision != 3 || extended.SectionsCount != 2 {
		t.Fatalf("редакция после вставки раздела: %d", extended.Revision)
	}
	checkTestCreationConflict(t, post(admin, answerID2, string(builderJSON(t, extended.testInput))), other.ID)
}

func testBuilderCreateRetry(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	s := &in.Sections[0]
	custom, inherited := s.Items[0], s.Items[1]
	if _, err := pool.Exec(ctx, `INSERT INTO questions(id, title, status, content, default_points)
		VALUES ($1, 'Первый', 'active', 'А', 2), ($2, 'Второй', 'active', 'Б', 3.75)`,
		custom.QuestionID, inherited.QuestionID); err != nil {
		t.Fatal(err)
	}
	in.Data.Description = "Два раздела"
	allowSkip, count := false, 1
	s.Data.Navigation.AllowSkip = &allowSkip
	s.SelectionMode, s.SelectionCount = "random", &count
	in.Sections = append(in.Sections, testSection{
		ID: answerID1, Name: "Пустой", SortOrder: 5, SelectionMode: "all", OrderMode: "sequential",
		Data: testSectionData{SchemaVersion: 1}, Items: []testItem{},
	})
	body := builderJSON(t, in)
	post := func(ctx context.Context) *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", testsPath, body, answerID3)
	}
	// Один POST ждёт вопрос, второй — завершения INSERT с тем же ключом.
	results := blockedRequests(t, ctx, pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE",
		[]any{inherited.QuestionID}, post, post)
	first := questionResult[testCard](t, results[0], 201)
	second := questionResult[testCard](t, results[1], 201)
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(first, getBuilderCard(t, ctx, admin, first.ID)) {
		t.Fatal("параллельные POST и повторное чтение вернули разные карточки")
	}
	if first.Revision != 5 || first.SectionsCount != 2 || first.QuestionsCount != 2 || first.SelectedQuestionsCount != 1 ||
		first.Status != "active" || first.CanPublish || first.PublishedVersion != nil ||
		first.CreatedBy == nil || *first.CreatedBy != admin.login || first.UpdatedBy == nil || *first.UpdatedBy != admin.login ||
		first.Sections[0].ID != in.Sections[0].ID || first.Sections[1].ID != answerID1 ||
		len(first.Sections[0].Items) != 2 || !reflect.DeepEqual(first.Data, in.Data) {
		t.Fatalf("создание с разделами: %s", builderJSON(t, first))
	}
	items := first.Sections[0].Items
	if items[0].ID != custom.ID || !items[0].IsRequired || items[0].PointsSource != "test" ||
		items[0].EffectivePoints != "1.2500" || items[1].ID != inherited.ID || items[1].Points != nil ||
		items[1].PointsSource != "question" || items[1].EffectivePoints != "3.7500" {
		t.Fatalf("размещения и баллы: %s", builderJSON(t, items))
	}
	checkBuilderJSON(t, items[0].Data, `{"schema_version":1,"extra":[12345678901234567]}`)

	// Значения sort_order определяют порядок независимо от порядка массивов.
	slices.Reverse(in.Sections[0].Items)
	slices.Reverse(in.Sections)
	equivalent := strings.Replace(string(builderJSON(t, in)), `"points":1.25`, `"points":1.2500`, 1)
	equivalent = strings.Replace(equivalent, custom.ID, strings.ToUpper(custom.ID), 1)
	retry := questionResult[testCard](t, admin.requestWithKey(ctx, "POST", testsPath, []byte(equivalent), answerID3), 201)
	if !reflect.DeepEqual(first, retry) {
		t.Fatal("нормализация изменила карточку")
	}
	for _, change := range [][2]string{
		{" Основы ", "Правки"}, {"Два раздела", "Другое описание"}, {`"allow_skip":false`, `"allow_skip":true`},
		{`"sort_order":5`, `"sort_order":7`}, {`"sort_order":2`, `"sort_order":3`}, {custom.ID, answerID2},
		{inherited.QuestionID, gapQuestionID}, {`"is_required":true`, `"is_required":false`},
		{`"points":1.25`, `"points":null`}, {"12345678901234567", "12345678901234568"},
	} {
		changed := strings.Replace(string(body), change[0], change[1], 1)
		checkTestCreationConflict(t, admin.requestWithKey(ctx, "POST", testsPath, []byte(changed), answerID3), first.ID)
	}
	if !reflect.DeepEqual(first, getBuilderCard(t, ctx, admin, first.ID)) {
		t.Fatal("конфликт создания изменил сохранённый тест")
	}

	if _, err := pool.Exec(ctx, `UPDATE questions SET title='Изменён', default_points=9, status='archive'
		WHERE id IN ($1, $2)`, custom.QuestionID, inherited.QuestionID); err != nil {
		t.Fatal(err)
	}
	retry = questionResult[testCard](t, post(ctx), 201)
	items = retry.Sections[0].Items
	if retry.ID != first.ID || retry.Revision != first.Revision || !retry.UpdatedAt.Equal(first.UpdatedAt) ||
		!retry.HasArchivedQuestions || items[0].EffectivePoints != "1.2500" || items[0].DefaultPoints != "9.0000" ||
		items[1].EffectivePoints != "9.0000" || items[1].QuestionRevision != 2 || items[1].QuestionTitle != "Изменён" {
		t.Fatalf("повтор после изменения банка вопросов: %s", builderJSON(t, retry))
	}
}

func testBuilderCreateRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	before := getBuilderCard(t, ctx, admin, publishedTestID)
	used := before.Sections[0]
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	in.Name = "Проверка отката"
	section := &in.Sections[0]
	section.ID = answerID2
	first, last := &section.Items[0], &section.Items[1]
	first.ID, first.QuestionID = answerID3, gapQuestionID
	last.ID, last.QuestionID = publishedTestID, before.Sections[1].Items[0].QuestionID
	post := func() *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", testsPath, builderJSON(t, in), publishedTestID)
	}
	checkRollback := func() {
		t.Helper()
		var clean bool
		err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM tests WHERE name=$1)
			AND NOT EXISTS (SELECT FROM test_sections WHERE id=$2)
			AND NOT EXISTS (SELECT FROM test_questions WHERE id=$3)`, in.Name, answerID2, answerID3).Scan(&clean)
		if err != nil || !clean || !reflect.DeepEqual(before, getBuilderCard(t, ctx, admin, publishedTestID)) {
			t.Fatalf("создание не откатилось полностью или затронуло чужой тест: %v", err)
		}
	}
	// Занятый UUID любого элемента должен отменить создание всего теста.
	for _, tc := range []struct {
		field *string
		id    string
	}{
		{&section.ID, used.ID}, {&section.ID, used.Items[0].ID},
		{&last.ID, used.Items[1].ID}, {&last.ID, used.ID},
	} {
		original := *tc.field
		*tc.field = tc.id
		checkQuestionHTTPError(t, post(), 409, "test_element_conflict", "sections")
		*tc.field = original
		checkRollback()
	}
	first.QuestionID = answerID1
	checkQuestionHTTPError(t, post(), 409, "test_question_unavailable", builderFirstItem+"question_id")
	checkRollback()

	// Пока POST ждёт блокировку, другой редактор архивирует вопрос.
	if err := pool.QueryRow(ctx, `INSERT INTO questions(title, status, content)
		VALUES ('Смена статуса', 'active', 'А') RETURNING id::text`).Scan(&first.QuestionID); err != nil {
		t.Fatal(err)
	}
	body := builderJSON(t, in)
	results := blockedRequests(t, ctx, pool, "UPDATE questions SET status='archive' WHERE id=$1", []any{first.QuestionID},
		func(ctx context.Context) *httptest.ResponseRecorder {
			return admin.requestWithKey(ctx, "POST", testsPath, body, publishedTestID)
		})
	checkQuestionHTTPError(t, results[0], 409, "test_question_unavailable", builderFirstItem+"question_id")
	if conflict := questionResult[testConflict](t, results[0], 409); conflict.QuestionID != first.QuestionID {
		t.Fatalf("не указан недоступный вопрос: %+v", conflict)
	}
	checkRollback()

	// Тот же ключ и исходные UUID пригодны после отката.
	first.QuestionID = gapQuestionID
	card := questionResult[testCard](t, post(), 201)
	if card.Revision != 4 || card.Sections[0].ID != section.ID || card.Sections[0].Items[1].ID != last.ID {
		t.Fatalf("создание после отката: %s", builderJSON(t, card))
	}
}

func testBuilderConcurrentIDs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, editor questionAdmin) {
	const sharedID = "60000000-0000-4000-8000-000000000001"
	request := func(actor questionAdmin, sectionID, itemID string) func(context.Context) *httptest.ResponseRecorder {
		in := checkBuilderInput(t, []byte(builderInputJSON), "")
		in.Name = "Конкурирующие UUID"
		s := &in.Sections[0]
		s.ID, s.Items = sectionID, s.Items[:1]
		s.Items[0].ID, s.Items[0].QuestionID = itemID, gapQuestionID
		body := builderJSON(t, in)
		return func(ctx context.Context) *httptest.ResponseRecorder {
			return actor.requestWithKey(ctx, "POST", testsPath, body, gapQuestionID)
		}
	}
	// После освобождения вопроса оба POST могут взять FOR SHARE одновременно.
	results := blockedRequests(t, ctx, pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE", []any{gapQuestionID},
		request(admin, sharedID, "60000000-0000-4000-8000-000000000002"),
		request(editor, "60000000-0000-4000-8000-000000000003", sharedID))
	if results[0].Code != 201 {
		slices.Reverse(results)
	}
	card := questionResult[testCard](t, results[0], 201)
	checkQuestionHTTPError(t, results[1], 409, "test_element_conflict", "sections")
	var count int
	err := pool.QueryRow(ctx, "SELECT count(*) FROM tests WHERE name=$1", card.Name).Scan(&count)
	if err != nil || count != 1 || card.Revision != 3 {
		t.Fatalf("конфликт UUID раздела и размещения: создано %d тестов, редакция %d, ошибка %v", count, card.Revision, err)
	}
}

// У каждого сценария свои разделы и размещения. Минимальные документы
// разделов позволяют обнаружить лишнюю запись значений по умолчанию.
func newStructureCard(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) testCard {
	t.Helper()
	var id string
	err := pool.QueryRow(ctx, `INSERT INTO tests(name) VALUES ('Структура') RETURNING id::text`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO test_sections(test_id, name, sort_order, passing_percent)
		VALUES ($1, 'Первый', 1, 50), ($1, 'Второй', 2, NULL)`, id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO test_questions(test_id, section_id, question_id, sort_order, points, is_required, data)
		SELECT s.test_id, s.id, q.id, f.ord, f.points, f.required, f.data::jsonb
		FROM (VALUES
			(1, 'A', 1, 1.25, true, '{"schema_version":1,"extra":{"n":9007199254740993,"flag":false}}'),
			(1, 'B', 2, NULL, false, '{"schema_version":1}'),
			(2, 'C', 1, 4, false, '{"schema_version":1}')
		) f(section_order, code, ord, points, required, data)
		JOIN test_sections s ON s.sort_order=f.section_order
		JOIN questions q ON q.code='structure-' || f.code
		WHERE s.test_id=$1`, id)
	if err != nil {
		t.Fatal(err)
	}
	card := getBuilderCard(t, ctx, admin, id)
	if card.QuestionsCount != 3 || card.Revision != 6 {
		t.Fatalf("ошибка подготовки состава: %s", builderJSON(t, card))
	}
	return card
}

// Вызываем синхронизацию в транзакции с заблокированным родителем.
// Для проверки ограничений БД можно передать заведомо неверный порядок.
func writeStructure(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string, next []testSection) error {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('lms.actor_login','bank.editor',true)
		FROM tests WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	card, err := readTestCard(ctx, tx, id)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := diffTestStructure(card.Sections, next)
	if err != nil {
		return err
	}
	if err := changes.lock(ctx, tx); err != nil {
		return err
	}
	if err := changes.apply(ctx, tx, id); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("ограничения должны быть проверены до COMMIT: %v", err)
	}
	return nil
}

func testBuilderStructure(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	var replacement string
	err := pool.QueryRow(ctx, `WITH added AS (
		INSERT INTO questions(code, title, status, content)
		SELECT 'structure-' || k, k, 'active', k FROM unnest(ARRAY['A','B','C','D']) q(k)
		RETURNING id, code
	) SELECT id::text FROM added WHERE code='structure-D'`).Scan(&replacement)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		delta int64
		edit  func(a, b *testSection)
	}{
		{"Unchanged", 0, func(a, b *testSection) {}},
		{"Equivalent", 0, func(a, b *testSection) {
			*a.PassingPercent, *a.Items[0].Points = "5e1", "1.25"
			a.Items[0].Data["extra"] = json.RawMessage(`{"flag":false,"n":9007199254740993.0}`)
			slices.Reverse(a.Items)
			*a, *b = *b, *a
		}},
		{"SectionOrder", 2, func(a, b *testSection) {
			a.SortOrder, b.SortOrder = b.SortOrder, a.SortOrder
		}},
		{"SectionNavigationAndOrder", 2, func(a, b *testSection) {
			allow, deny, count := true, false, 1
			a.SortOrder, b.SortOrder = b.SortOrder, a.SortOrder
			a.Data.Navigation = testNavigationOverrides{AllowBack: &deny, AllowSkip: &allow}
			b.Data.Navigation = testNavigationOverrides{Mode: ptr("free"), AllowSkip: &deny}
			a.Data.Instructions = "  Вводная часть\nСледующая строка  "
			a.SelectionMode, a.SelectionCount, a.OrderMode = "random", &count, "sequential"
			b.SelectionMode, b.SelectionCount, b.OrderMode = "all", nil, "random"
		}},
		{"ItemOrder", 2, func(a, b *testSection) {
			a.Items[0].SortOrder, a.Items[1].SortOrder = 2, 1
		}},
		{"Move", 1, func(a, b *testSection) {
			b.Items = append(b.Items, a.Items[1])
			a.Items = a.Items[:1]
		}},
		{"MoveToNewAndDeleteSource", 4, func(a, b *testSection) {
			// Новый раздел занимает тот же sort_order, пока старый ещё существует.
			a.ID, a.Name = "71000000-0000-4000-8000-000000000001", "Новый"
		}},
		{"Swap", 4, func(a, b *testSection) {
			x, y := &a.Items[0], &a.Items[1]
			x.QuestionID, y.QuestionID = y.QuestionID, x.QuestionID
		}},
		{"Cycle", 6, func(a, b *testSection) {
			x, y, z := &a.Items[0], &a.Items[1], &b.Items[0]
			x.QuestionID, y.QuestionID, z.QuestionID = y.QuestionID, z.QuestionID, x.QuestionID
		}},
		{"CycleAndMoveToNewSection", 8, func(a, b *testSection) {
			// Все три ссылки заменяются, а исходный раздел удаляется тем же PUT.
			// UUID, баллы и дополнительные JSONB-поля принадлежат размещению.
			a.ID, a.Name = "71000000-0000-4000-8000-000000000003", "Задания"
			x, y, z := &a.Items[0], &a.Items[1], &b.Items[0]
			x.QuestionID, y.QuestionID, z.QuestionID = z.QuestionID, x.QuestionID, y.QuestionID
			x.SortOrder, y.SortOrder = y.SortOrder, x.SortOrder
		}},
		{"ReplaceAndMove", 2, func(a, b *testSection) {
			x := a.Items[0]
			x.QuestionID, x.SortOrder = replacement, 2
			*x.Points, x.IsRequired = "99999999.9999", false
			x.Data["label"] = json.RawMessage(`"после переноса"`)
			b.Items = append(b.Items, x)
			a.Items = a.Items[1:]
		}},
		{"ReuseRemovedQuestion", 3, func(a, b *testSection) {
			a.Items[0].QuestionID = a.Items[1].QuestionID
			a.Items = a.Items[:1]
		}},
		{"NewPlacement", 2, func(a, b *testSection) {
			a.Items[0].ID = "71000000-0000-4000-8000-000000000002"
		}},
		{"Settings", 2, func(a, b *testSection) {
			count, seconds, skip, percent := 1, 30, false, testNumber("75.5")
			a.Code, a.Name = ptr("SEC"), "Обновлённый"
			a.SelectionMode, a.SelectionCount, a.OrderMode = "random", &count, "random"
			a.PassingPercent, a.TimeLimitSeconds = &percent, &seconds
			a.Data.Instructions, a.Data.Navigation.AllowSkip = "Инструкция", &skip
			a.Items[0].Points, a.Items[0].IsRequired = nil, false
			a.Items[0].Data["extra"] = json.RawMessage(`{"n":9007199254740992,"flag":false}`)
		}},
		{"ExtraOnly", 1, func(a, b *testSection) {
			a.Items[0].Data["extra"] = json.RawMessage(`{"n":9007199254740992,"flag":false}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := newStructureCard(t, ctx, pool, admin)
			in := checkBuilderInput(t, builderJSON(t, testCreationFields(before.testInput)), "")
			tc.edit(&in.Sections[0], &in.Sections[1])
			next := checkBuilderInput(t, builderJSON(t, in), "")
			request := before
			request.Sections = next.Sections
			after := putBuilderCard(t, ctx, admin, request)
			// По одному срабатыванию touch_parent на каждую записанную строку.
			// Перенос даёт +1, замена вопроса под прежним UUID даёт +2.
			if after.Revision != before.Revision+tc.delta ||
				(tc.delta == 0 && !reflect.DeepEqual(before, after)) ||
				(tc.delta > 0 && (after.UpdatedBy == nil || *after.UpdatedBy != "bank.editor")) {
				t.Fatalf("ожидался прирост редакции %d, карточка: %s", tc.delta, builderJSON(t, after))
			}
			var same bool
			got, want := testCreationFields(after.testInput).Sections, testCreationFields(*next).Sections
			err := pool.QueryRow(ctx, "SELECT $1::jsonb = $2::jsonb", got, want).Scan(&same)
			if err != nil || !same {
				t.Fatalf("состав после записи: %s, ожидалось %s, ошибка %v", builderJSON(t, got), builderJSON(t, want), err)
			}
			if !reflect.DeepEqual(after, putBuilderCard(t, ctx, admin, after)) {
				t.Fatal("повторная запись сохранённой структуры изменила карточку")
			}
		})
	}
	t.Run("Rollback", func(t *testing.T) { testStructureRollback(t, ctx, pool, admin) })
}

func testStructureRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	before := newStructureCard(t, ctx, pool, admin)
	foreign := getBuilderCard(t, ctx, admin, publishedTestID)
	for _, tc := range []struct {
		name, code, field string
		edit              func(a, b *testSection)
	}{
		{"Duplicate", "test_validation_failed", "sections[1].items[0].question_id", func(a, b *testSection) {
			b.Items[0].QuestionID = a.Items[0].QuestionID
		}},
		{"ForeignSection", "test_element_conflict", "sections", func(a, b *testSection) {
			a.ID = foreign.Sections[0].ID
		}},
		{"ForeignItem", "test_element_conflict", "sections", func(a, b *testSection) {
			a.Items[1].ID = foreign.Sections[0].Items[0].ID
		}},
		{"RemovedItemAsSection", "test_element_conflict", "sections", func(a, b *testSection) {
			b.ID, a.Items = a.Items[1].ID, a.Items[:1]
		}},
		{"RemovedSectionAsItem", "test_element_conflict", "sections", func(a, b *testSection) {
			a.Items[0].ID, b.ID = b.ID, creationID("test_sections", before.ID, "replacement").String()
		}},
		{"UnknownReplacement", "test_question_unavailable", builderFirstItem + "question_id", func(a, b *testSection) {
			a.Items[0].QuestionID = "72000000-0000-4000-8000-000000000001"
		}},
		// В обход проверки входного документа создаём конфликт порядка.
		// Сначала запись выполняет перенос, удаление и повторную вставку.
		{"SectionOrder", "23505", "test_sections_test_id_sort_order_key", func(a, b *testSection) {
			a.SortOrder = b.SortOrder
		}},
		{"ItemOrder", "23505", "test_questions_section_id_sort_order_key", func(a, b *testSection) {
			a.Items[1].SortOrder = a.Items[0].SortOrder
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := testCreationFields(before.testInput).Sections
			a, b := &next[0], &next[1]
			if tc.code == "23505" {
				b.ID = "71000000-0000-4000-8000-000000000004"
				a.Items[0].QuestionID, a.Items[1].QuestionID = a.Items[1].QuestionID, a.Items[0].QuestionID
			}
			tc.edit(a, b)
			err := writeStructure(t, ctx, pool, before.ID, next)
			var pg *pgconn.PgError
			var problem *testError
			var conflict *testConflict
			switch {
			case errors.As(err, &pg):
				if pg.Code != tc.code || pg.ConstraintName != tc.field {
					t.Fatalf("ожидалась ошибка %s до COMMIT, получено %v", tc.field, err)
				}
			case errors.As(err, &problem):
				checkTestProblem(t, problem, tc.code, tc.field)
			case errors.As(err, &conflict):
				checkTestProblem(t, &conflict.testError, tc.code, tc.field)
			default:
				t.Fatalf("ожидалась ошибка %s, получено %v", tc.code, err)
			}
			if !reflect.DeepEqual(before, getBuilderCard(t, ctx, admin, before.ID)) ||
				!reflect.DeepEqual(foreign, getBuilderCard(t, ctx, admin, foreign.ID)) {
				t.Fatal("после отката изменился состав или редакция своего либо чужого теста")
			}
		})
	}
}

func testBuilderUpdate(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, editor questionAdmin) {
	before := questionResult[testCard](t, admin.request(ctx, "POST", testsPath, []byte(simpleTestBody)), 201)
	next := getBuilderCard(t, ctx, editor, before.ID)
	next.Code, next.Name, next.Status, next.AccessMode = ptr("Э-1"), "Экзамен", "active", "open"
	percent, seconds, days, validity := testNumber("75.5"), 75, 4, 300
	next.PassingPercent, next.TimeLimitSeconds = &percent, &seconds
	next.CompletionPeriodDays, next.ResultValidityDays = &days, &validity
	next.Data.Description = "  <Описание>\n\nТест  "
	next.Data.Instructions = " Правила\r\n\tпрохождения\n"
	next.Data.CompletionMessage = "\nГотово!  "
	next.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: false}
	next.Data.Display.ShowTimer = false
	next.Data.Results = testResults{ShowPoints: true, ShowFeedback: true}
	next.Data.DeadlinePolicy = "soft"
	next.Data.GradingScale = testGradingScale{Enabled: true, Boundaries: []testGradeBoundary{
		{Percent: "0", Grade: "Повторить"}, {Percent: "80", Grade: "Хорошо"},
	}}
	next.Sections[0].Name = "Проверка"
	next.Sections[0].Items = []testItem{builderItem(next.ID, gapQuestionID)}
	// Пока PUT ожидает FOR SHARE, в банке меняется стоимость вопроса.
	w := blockedRequests(t, ctx, pool, "UPDATE questions SET default_points=5.4321 WHERE id=$1",
		[]any{gapQuestionID}, builderEdit(t, editor, next))[0]
	saved := questionResult[testCard](t, w, 200)
	if saved.Revision != before.Revision+3 || saved.CreatedBy == nil || *saved.CreatedBy != admin.login ||
		saved.UpdatedBy == nil || *saved.UpdatedBy != editor.login || !saved.CreatedAt.Equal(before.CreatedAt) ||
		!saved.UpdatedAt.After(before.UpdatedAt) || !saved.CanPublish || len(saved.Warnings) != 0 ||
		saved.QuestionsCount != 1 || saved.Sections[0].Items[0].EffectivePoints != "5.4321" ||
		!reflect.DeepEqual(saved, getBuilderCard(t, ctx, admin, saved.ID)) {
		t.Fatalf("обновление всей карточки: %s", w.Body)
	}
	var same bool
	err := pool.QueryRow(ctx, "SELECT $1::jsonb = $2::jsonb",
		testCreationFields(saved.testInput), next.testInput).Scan(&same)
	if err != nil || !same {
		t.Fatalf("потеряны изменения карточки: %v, %s", err, w.Body)
	}

	// Старую редакцию отклоняем до проверки ошибочных полей.
	before.Name = ""
	checkQuestionHTTPError(t, builderEdit(t, admin, before)(ctx), 409, "test_revision_conflict", "revision")
	before.Revision = saved.Revision
	checkQuestionHTTPError(t, builderEdit(t, admin, before)(ctx), 400, "test_validation_failed", "name")
	before.ID = answerID1
	checkQuestionHTTPError(t, builderEdit(t, admin, before)(ctx), 404, "test_not_found", "id")

	next.Revision, *next.PassingPercent = saved.Revision, "755e-1"
	next.Data.GradingScale.Boundaries[1].Percent = "80.00"
	if !reflect.DeepEqual(putBuilderCard(t, ctx, admin, next), saved) {
		t.Fatal("эквивалентные проценты изменили редакцию, время или автора")
	}
	next.Data.GradingScale.Boundaries[1].Percent = "80.01"
	changed := putBuilderCard(t, ctx, admin, next)
	if changed.Revision != saved.Revision+1 || changed.Data.GradingScale.Boundaries[1].Percent != "80.01" {
		t.Fatal("изменение только границы шкалы не записано")
	}
	changed.Code, changed.PassingPercent, changed.TimeLimitSeconds = nil, nil, nil
	changed.CompletionPeriodDays, changed.ResultValidityDays = nil, nil
	cleared := putBuilderCard(t, ctx, editor, changed)
	if cleared.Revision != changed.Revision+1 || cleared.CanPublish || cleared.Code != nil ||
		cleared.PassingPercent != nil || cleared.TimeLimitSeconds != nil ||
		cleared.CompletionPeriodDays != nil || cleared.ResultValidityDays != nil {
		t.Fatalf("не очищены необязательные поля: %s", builderJSON(t, cleared))
	}
}

func builderItem(testID, questionID string) testItem {
	return testItem{
		ID: creationID("item", testID, questionID).String(), QuestionID: questionID,
		SortOrder: 1, Data: testQuestionData{"schema_version": json.RawMessage("1")},
	}
}

func testBuilderEditors(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, editor questionAdmin) {
	first := questionResult[testCard](t, admin.request(ctx, "POST", testsPath, []byte(simpleTestBody)), 201)
	second := getBuilderCard(t, ctx, editor, first.ID)
	// Оба редактора одновременно переводят исходный тест версии 1 на разные пороги.
	edit := func(card *testCard, name string, points testNumber) {
		card.Name, card.Sections[0].Name = name, name
		card.Data.SchemaVersion, card.Data.PassingMode, card.PassingPoints = 2, "points", &points
		section := &card.Sections[0]
		section.Data.SchemaVersion, section.Data.PassingMode, section.PassingPoints = 2, "points", &points
	}
	edit(&first, admin.login, "90071992547409.1234")
	edit(&second, editor.login, "90071992547409.1235")
	results := blockedRequests(t, ctx, pool, "SELECT id FROM tests WHERE id=$1 FOR UPDATE", []any{first.ID},
		builderEdit(t, admin, first), builderEdit(t, editor, second))
	if results[0].Code != 200 {
		slices.Reverse(results)
	}
	winner := questionResult[testCard](t, results[0], 200)
	checkQuestionHTTPError(t, results[1], 409, "test_revision_conflict", "revision")
	if winner.Revision != first.Revision+2 || winner.UpdatedBy == nil || *winner.UpdatedBy != winner.Name ||
		winner.Name != winner.Sections[0].Name || (winner.Name != first.Name && winner.Name != second.Name) ||
		!reflect.DeepEqual(winner, getBuilderCard(t, ctx, admin, first.ID)) {
		t.Fatalf("правки двух редакторов смешались: %s", results[0].Body)
	}
	want := first.PassingPoints
	if winner.Name == second.Name {
		want = second.PassingPoints
	}
	checkBuilderJSON(t, winner.PassingPoints, string(*want))
	checkBuilderJSON(t, winner.Sections[0].PassingPoints, string(*want))
}

func testBuilderPlacements(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, bank questionAdmin) {
	q := bank.create(t, ctx, questionSamples()[2])
	before := questionResult[testCard](t, admin.request(ctx, "POST", testsPath, []byte(simpleTestBody)), 201)
	next := getBuilderCard(t, ctx, admin, before.ID)
	next.Name = "С вопросом"
	item := builderItem(next.ID, q.ID)
	next.Sections[0].Items = []testItem{item}
	w := blockedRequests(t, ctx, pool, "UPDATE questions SET status='archive' WHERE id=$1",
		[]any{q.ID}, builderEdit(t, admin, next))[0]
	conflict := questionResult[testConflict](t, w, 409)
	checkTestProblem(t, &conflict.testError, "test_question_unavailable", builderFirstItem+"question_id")
	if conflict.QuestionID != q.ID || !reflect.DeepEqual(before, getBuilderCard(t, ctx, admin, before.ID)) {
		t.Fatalf("конфликт добавления архивного вопроса: %s", w.Body)
	}

	q = bank.read(t, ctx, q.ID)
	q.Status = questionActive
	q = bank.save(t, ctx, q)
	saved := putBuilderCard(t, ctx, admin, next)
	if saved.QuestionsCount != 1 || saved.Sections[0].Items[0].QuestionRevision != q.Revision ||
		bank.read(t, ctx, q.ID).TestsCount != 1 {
		t.Fatalf("добавление после активации: %s", builderJSON(t, saved))
	}
	q.Status = questionArchive
	body := questionBody(t, q.questionUpdateInput)
	archive := func(ctx context.Context) *httptest.ResponseRecorder {
		return bank.request(ctx, "PUT", q.path(), body)
	}
	checkConfirmation(t, archive(ctx), 1)

	// Оба API ждут один вопрос. Если первым успел банк, ему ещё нужно
	// подтверждение. После удаления размещения оно уже не требуется.
	saved.Sections[0].Items = []testItem{}
	results := blockedRequests(t, ctx, pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE",
		[]any{q.ID}, builderEdit(t, admin, saved), archive)
	var removed testCard
	var archived savedQuestion
	for _, result := range results {
		if result.Code == 409 {
			checkConfirmation(t, result, 1)
			result = archive(ctx)
		}
		switch questionResult[struct{ ID string }](t, result, 200).ID {
		case saved.ID:
			removed = questionResult[testCard](t, result, 200)
		case q.ID:
			archived = questionResult[savedQuestion](t, result, 200)
		}
	}
	usage := questionResult[questionUsagePage](t, bank.request(ctx, "GET", q.path()+"/tests", nil), 200)
	if removed.Revision != saved.Revision+1 || removed.QuestionsCount != 0 || removed.HasArchivedQuestions ||
		archived.Status != questionArchive || archived.Revision != q.Revision+1 || archived.TestsCount != 0 ||
		usage.Total != 0 || len(usage.Items) != 0 || !reflect.DeepEqual(removed, getBuilderCard(t, ctx, admin, saved.ID)) {
		t.Fatalf("удаление и смена статуса: %+v, %+v, %+v", removed, archived, usage)
	}
}

func testBuilderReplacements(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin, editor, bank questionAdmin) {
	questions := []savedQuestion{bank.create(t, ctx, questionSamples()[0]), bank.create(t, ctx, questionSamples()[2])}
	cards := make(map[string]testCard)
	var edits []func(context.Context) *httptest.ResponseRecorder
	for i, actor := range []questionAdmin{admin, editor} {
		test := newQuestionTest(t, ctx, pool, actor.login, actor.login, "active")
		if _, err := pool.Exec(ctx, insertPlacement, test.ID, test.SectionID, questions[i].ID, "2.5"); err != nil {
			t.Fatal(err)
		}
		card := getBuilderCard(t, ctx, actor, test.ID)
		card.Sections[0].Items[0].QuestionID = questions[1-i].ID
		cards[card.ID] = card
		edits = append(edits, builderEdit(t, actor, card))
	}
	// В двух тестах одновременно заменяем A на B и B на A.
	results := blockedRequests(t, ctx, pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE",
		[]any{questions[0].ID}, edits...)
	for _, w := range results {
		got := questionResult[testCard](t, w, 200)
		want := cards[got.ID]
		item := got.Sections[0].Items[0]
		expected := want.Sections[0].Items[0]
		q := bank.read(t, ctx, expected.QuestionID)
		usage := questionResult[questionUsagePage](t, bank.request(ctx, "GET", q.path()+"/tests", nil), 200)
		if got.Revision != want.Revision+2 || !got.CanPublish || got.QuestionsCount != 1 ||
			item.ID != expected.ID || item.QuestionID != q.ID || item.QuestionType != q.Type ||
			item.QuestionRevision != q.Revision || item.EffectivePoints != "2.5000" ||
			q.TestsCount != 1 || usage.Total != 1 || len(usage.Items) != 1 || usage.Items[0].ID != got.ID ||
			usage.Items[0].SectionID != got.Sections[0].ID || usage.Items[0].PointsSource != "test" ||
			usage.Items[0].Points != item.EffectivePoints {
			t.Fatalf("замена и использование вопроса: %s, %+v", w.Body, usage)
		}
	}

	// Архивный вопрос можно перенести вместе с размещением. Заменить
	// им другой вопрос или добавить его под новым UUID уже нельзя.
	q := questions[0]
	q.Status, q.Confirmation = questionArchive, &questionConfirmation{TestsCount: 1}
	q = bank.save(t, ctx, q)
	for id, card := range cards {
		saved := getBuilderCard(t, ctx, admin, id)
		if card.Sections[0].Items[0].QuestionID == q.ID {
			placement := saved.Sections[0].Items[0].ID
			saved.Sections[0].ID = creationID("section", id, "new").String()
			saved = putBuilderCard(t, ctx, admin, saved)
			if saved.CanPublish || !saved.HasArchivedQuestions || len(saved.Warnings) != 1 ||
				saved.Sections[0].Items[0].ID != placement || saved.Sections[0].Items[0].QuestionStatus != questionArchive {
				t.Fatalf("перенос архивного вопроса: %s", builderJSON(t, saved))
			}
			saved.Sections[0].Items[0].ID = creationID("item", id, "new").String()
		} else {
			saved.Sections[0].Items[0].QuestionID = q.ID
		}
		w := builderEdit(t, admin, saved)(ctx)
		checkQuestionHTTPError(t, w, 409, "test_question_unavailable", builderFirstItem+"question_id")
		if questionResult[testConflict](t, w, 409).QuestionID != q.ID {
			t.Fatalf("нет UUID неактивного вопроса: %s", w.Body)
		}
	}
}

// Фикстуры конструктора и восстановления создают одну завершённую
// попытку из первой публикации. Весь сценарий выполняется одним запросом.
const startPublishedFixture = `
		UPDATE test_assignments SET status='in_progress', started_at=now(), attempts_started=1
			WHERE assignment_key='done';
		INSERT INTO test_assignment_attempts(assignment_id, attempt_number, started_at, issued_count)
			SELECT id, 1, started_at, 1 FROM test_assignments WHERE assignment_key='done';
`

const finishPublishedFixture = `
		INSERT INTO test_answer_attempts(assignment_answer_id, sequence_number, event_type, answer, is_correct, score, answered_at)
			SELECT r.id, 1, 'submitted', r.answer, r.is_correct, r.score, r.answered_at
			FROM test_assignment_answers r JOIN test_assignments a ON a.id=r.assignment_id WHERE a.assignment_key='done';
		UPDATE test_assignment_attempts p SET status='completed', finished_at=now(), finish_reason='submitted',
			score=r.score, max_score=r.max_score, score_percent=100, is_passed=true, is_diagnostic=false, grade='Отлично'
			FROM test_assignment_answers r JOIN test_assignments a ON a.id=r.assignment_id
			WHERE p.id=r.attempt_id AND a.assignment_key='done';
		UPDATE test_assignments a SET status='completed', finished_at=p.finished_at, finish_reason=p.finish_reason,
			credited_attempt_id=p.id, score=p.score, max_score=p.max_score, score_percent=p.score_percent,
			is_passed=p.is_passed, grade=p.grade
			FROM test_assignment_attempts p WHERE a.id=p.assignment_id AND a.assignment_key='done';
		INSERT INTO test_assignment_commands(assignment_id, request_id, action, request_hash, attempt_id, accepted_revision)
			SELECT id, gen_random_uuid(), 'finish', sha256(id::text::bytea), credited_attempt_id, revision
			FROM test_assignments WHERE assignment_key='done';`

func testBuilderPublished(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	// Выдаём вопрос из снимка публикации. Его текущая редакция в банке
	// может отличаться. Второе назначение пока не начато.
	_, err := pool.Exec(ctx, `
		WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Сидоров') RETURNING id)
		INSERT INTO test_assignments(test_id, test_version_id, collaborator_id, source_type, creation_method, assignment_key)
			SELECT v.test_id, v.id, p.id, 'manual', 'manual', k
			FROM test_versions v CROSS JOIN person p CROSS JOIN unnest(ARRAY['done','pending']) k
			WHERE v.test_id='`+publishedTestID+`' AND v.version=1;
		`+startPublishedFixture+`
		INSERT INTO test_assignment_answers(assignment_id, attempt_id, section_position, max_answer_attempts, question_id, question_revision, section_id, item_id,
			position, max_score, score, is_correct, started_at, answered_at, answer)
			SELECT a.id, p.id, 1, 1, (item->>'question_id')::uuid, (item->>'question_revision')::bigint,
				(v.data #>> '{sections,0,id}')::uuid, (item->>'id')::uuid,
				1, 3.4567, 3.4567, true, now(), now(), '{"schema_version":1,"text":"Ответ"}'
			FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
			JOIN test_assignment_attempts p ON p.assignment_id=a.id
			CROSS JOIN LATERAL (SELECT v.data #> '{sections,0,items,0}' AS item) issued
			WHERE a.assignment_key='done';
		`+finishPublishedFixture)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var result string
		err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
			(SELECT jsonb_agg(v ORDER BY version) FROM test_versions v WHERE test_id=$1),
			(SELECT jsonb_agg(a ORDER BY id) FROM test_assignments a WHERE test_id=$1),
			(SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p),
			(SELECT jsonb_agg(r ORDER BY id) FROM test_assignment_answers r),
			(SELECT jsonb_agg(e ORDER BY id) FROM test_answer_attempts e),
			(SELECT jsonb_agg(c ORDER BY assignment_id, request_id) FROM test_assignment_commands c),
			(SELECT jsonb_agg(s ORDER BY id) FROM v_test_results s WHERE test_id=$1)
		)::text WHERE EXISTS (SELECT FROM v_test_results WHERE test_id=$1 AND is_passed AND grade='Отлично')
			AND EXISTS (SELECT FROM test_assignment_answers WHERE score=3.4567 AND answer IS NOT NULL)`,
			publishedTestID).Scan(&result)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := snapshot()
	card := getBuilderCard(t, ctx, admin, publishedTestID)
	card.Name, card.PassingPercent = "Незавершённый", nil
	card.Sections = card.Sections[1:]
	card.Sections[0].Items = []testItem{}
	saved := putBuilderCard(t, ctx, admin, card)
	if saved.Status != "active" || saved.CanPublish || !saved.HasUnpublishedChanges || saved.QuestionsCount != 0 ||
		saved.SectionsCount != 1 || saved.Revision != card.Revision+5 || saved.PublishedVersion == nil ||
		*saved.PublishedVersion != 1 || !saved.PublishedAt.Equal(*card.PublishedAt) || len(saved.Warnings) != 2 ||
		snapshot() != before {
		t.Fatalf("сохранение незавершённого опубликованного теста: %s", builderJSON(t, saved))
	}
	saved.Status = "closed"
	closed := putBuilderCard(t, ctx, admin, saved)
	if closed.Revision != saved.Revision+1 || closed.Status != "closed" || snapshot() != before {
		t.Fatal("смена статуса затронула публикацию, назначения, ответы или результаты")
	}
	closed.Data.SchemaVersion, closed.Data.PassingMode = 2, "none"
	updated := putBuilderCard(t, ctx, admin, closed)
	if updated.Revision != closed.Revision+1 || updated.Sections[0].Data.SchemaVersion != 1 || snapshot() != before {
		t.Fatal("переход на версию 2 изменил старый раздел, публикацию или прохождения")
	}
}

func testBuilderExtendedList(t *testing.T, ctx context.Context, admin questionAdmin) {
	create := func(name, mode, points string) testCard {
		t.Helper()
		body := fmt.Sprintf(`{"name":%q,"data":{"schema_version":2,"passing_mode":%q},"passing_points":%s}`, name, mode, points)
		return questionResult[testCard](t, admin.request(ctx, "POST", testsPath, []byte(body)), 201)
	}
	large := create("Предел", "points", "99999999999999.9999")
	diagnostic := create("Диагностика", "none", "null")
	pending := create("Ожидает", "points", "null")
	search := func(query string) testPage[testListItem] {
		t.Helper()
		w := admin.request(ctx, "GET", testsPath+"?limit=100&q="+url.QueryEscape(query), nil)
		page := questionResult[testPage[testListItem]](t, w, 200)
		checkBuilderJSON(t, page, w.Body.String())
		return page
	}
	for _, query := range []string{"99999999999999,9999", "99999999999999.9999"} {
		page := search(query)
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != large.ID {
			t.Fatalf("поиск по точному порогу %q: %+v", query, page)
		}
		checkBuilderJSON(t, page.Items[0], `{"id":"`+large.ID+`","name":"Предел","code":null,"status":"draft",
			"sections_count":1,"questions_count":0,"selected_questions_count":0,"passing_mode":"points",
			"passing_percent":null,"passing_points":99999999999999.9999,"published_version":null,"published_at":null}`)
	}
	for _, tc := range []struct{ query, want, exclude string }{
		{"Без общего порога", diagnostic.ID, pending.ID},
		{"Не задан", pending.ID, diagnostic.ID},
		{"В баллах", large.ID, diagnostic.ID},
	} {
		page := search(tc.query)
		found := false
		for _, item := range page.Items {
			if item.ID == tc.exclude {
				t.Errorf("поиск %q вернул лишний тест %s", tc.query, item.Name)
			}
			found = found || item.ID == tc.want
		}
		if !found {
			t.Errorf("поиск %q пропустил тест %s", tc.query, tc.want)
		}
	}
	if s := diagnostic.Sections[0]; s.Data.SchemaVersion != 2 || s.Data.PassingMode != "none" {
		t.Fatalf("автоматический раздел теста версии 2: %+v", s)
	}
}

func testBuilderOptionLimits(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	// Несовместимый JSONB банка не должен ломать весь список или попадать в выдачу.
	for _, tc := range []struct{ data, want string }{
		{`{"schema_version":2}`, "1"},
		{`{"schema_version":2,"settings":{"max_attempts":2147483647}}`, "2147483647"},
		{`{"schema_version":2,"settings":{"max_attempts":2147483648}}`, "null"},
		{`{"schema_version":2,"settings":{"max_attempts":1.5}}`, "null"},
		{`{"schema_version":2,"settings":{"max_attempts":{"text":"Скрытый эталон"}}}`, "null"},
		{`{"schema_version":2,"settings":[]}`, "null"},
		{`{"schema_version":3,"settings":{"max_attempts":42}}`, "null"},
	} {
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO questions(title, status, content, data)
			VALUES ('Проверка лимита', 'active', 'Формулировка', $1) RETURNING id::text`, tc.data).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		w := admin.request(ctx, "GET", optionsPath+"?q="+url.QueryEscape("Проверка лимита"), nil)
		page := questionResult[testPage[testQuestionOption]](t, w, 200)
		checkBuilderJSON(t, page, w.Body.String())
		if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != id {
			t.Fatalf("выдача для %s: %s", tc.data, w.Body)
		}
		checkBuilderJSON(t, page.Items[0].DefaultMaxAnswerAttempts, tc.want)
		if _, err := pool.Exec(ctx, "UPDATE questions SET status='archive' WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
	}
}

func testBuilderExtended(t *testing.T, ctx context.Context, admin, editor, bank questionAdmin) {
	q := questionWithData(questionGapFill, gapDocumentV2)
	q.Title = "Расширенный вопрос"
	extended := bank.create(t, ctx, q)
	legacy := bank.create(t, ctx, questionSamples()[0])
	options := admin.request(ctx, "GET", optionsPath+"?q="+url.QueryEscape(q.Title), nil)
	checkQuestionResponse(t, options, 200, `{"total":1,"items":[{
		"id":"`+extended.ID+`","title":"Расширенный вопрос","code":null,"type":"gap_fill",
		"status":"active","revision":1,"default_points":1,"default_max_answer_attempts":73}]}`)
	in := checkBuilderInput(t, []byte(builderV2Input("percent", "percent")), "")
	in.Data.PassingMode, in.PassingPercent = "points", nil
	total, threshold, limit := testNumber("99999999999999.9998"), testNumber("90071992547409.9999"), 2147483647
	in.PassingPoints = &total
	in.Data.Attempts = &testAttempts{Limit: 3, AllowAfterPass: true, IntervalSeconds: 17, ResultPolicy: "last"}
	in.Data.Navigation.ShowQuestionMap = new(bool)
	s := &in.Sections[0]
	s.ID = creationID("section", extended.ID, "first").String()
	s.Data.PassingMode, s.PassingPercent, s.PassingPoints = "points", nil, &threshold
	show := true
	s.Data.Navigation.ShowQuestionMap = &show
	for i, id := range []string{extended.ID, legacy.ID} {
		s.Items[i].ID = creationID("item", s.ID, id).String()
		s.Items[i].QuestionID = id
	}
	s.Items[0].MaxAnswerAttempts = &limit
	body := string(builderJSON(t, in))
	post := func(data string) *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", testsPath, []byte(data), extended.ID)
	}
	first := questionResult[testCard](t, post(body), 201)
	if first.Revision != 4 || !reflect.DeepEqual(first, getBuilderCard(t, ctx, editor, first.ID)) ||
		!reflect.DeepEqual(first.Data, in.Data) || !reflect.DeepEqual(first.Sections[0].Data, s.Data) {
		t.Fatalf("карточка после создания: %s", builderJSON(t, first))
	}
	checkBuilderJSON(t, first.PassingPoints, string(total))
	checkBuilderJSON(t, first.Sections[0].PassingPoints, string(threshold))
	checkBuilderJSON(t, first.Sections[0].Items[0].MaxAnswerAttempts, "2147483647")
	checkBuilderJSON(t, first.Sections[0].Items[1].MaxAnswerAttempts, "null")
	checkBuilderJSON(t, first.Sections[0].Items[0].DefaultMaxAnswerAttempts, "73")
	checkBuilderJSON(t, first.Sections[0].Items[1].DefaultMaxAnswerAttempts, "1")
	for _, change := range [][2]string{
		{string(total), "99999999999999.9999"}, {string(threshold), "90071992547409.9998"},
		{"2147483647", "2147483646"}, {"2147483647", "null"}, {"last", "best"},
	} {
		checkTestCreationConflict(t, post(strings.Replace(body, change[0], change[1], 1)), first.ID)
	}
	equivalent := strings.Replace(body, string(total), "999999999999999998e-4", 1)
	equivalent = strings.Replace(equivalent, string(threshold), "900719925474099999e-4", 1)
	if !reflect.DeepEqual(questionResult[testCard](t, post(equivalent), 201), first) {
		t.Fatal("повтор POST с эквивалентными порогами изменил карточку")
	}
	request := testCard{testInput: *checkBuilderInput(t, []byte(equivalent), ""), ID: first.ID, Revision: first.Revision}
	if !reflect.DeepEqual(putBuilderCard(t, ctx, editor, request), first) {
		t.Fatal("эквивалентные баллы изменили редакцию, дату или автора")
	}

	// Лимит банка меняется без записи теста и не входит в сравнение повтора POST.
	extended.Data = json.RawMessage(strings.Replace(gapDocumentV2, `"max_attempts":73`, `"max_attempts":5`, 1))
	bank.save(t, ctx, extended)
	retry := questionResult[testCard](t, post(body), 201)
	checkBuilderJSON(t, retry.Sections[0].Items[0].DefaultMaxAnswerAttempts, "5")
	checkBuilderJSON(t, retry.Sections[0].Items[0].MaxAnswerAttempts, "2147483647")
	if retry.Revision != first.Revision || !retry.UpdatedAt.Equal(first.UpdatedAt) ||
		!reflect.DeepEqual(putBuilderCard(t, ctx, editor, first), retry) {
		t.Fatal("обновление лимита банка изменило тест")
	}
	testBuilderDowngrade(t, ctx, editor, retry)
	testBuilderExtendedEdits(t, ctx, editor, retry)
	if got := bank.read(t, ctx, extended.ID); got.Revision != 2 {
		t.Fatal("изменение размещений затронуло банк вопросов")
	}
}

func testBuilderDowngrade(t *testing.T, ctx context.Context, editor questionAdmin, saved testCard) {
	next := getBuilderCard(t, ctx, editor, saved.ID)
	section := &next.Sections[0]
	section.Data, section.PassingPoints = testSectionData{SchemaVersion: 1}, nil
	checkQuestionHTTPError(t, builderEdit(t, editor, next)(ctx), 400, "test_validation_failed", "sections[0].data.schema_version")
	next.Data, next.PassingPoints, section.Items[0].MaxAnswerAttempts = defaultTestData(), nil, nil
	checkQuestionHTTPError(t, builderEdit(t, editor, next)(ctx), 400, "test_validation_failed", "data.schema_version")
	next.Revision--
	checkQuestionHTTPError(t, builderEdit(t, editor, next)(ctx), 409, "test_revision_conflict", "revision")
	if !reflect.DeepEqual(saved, getBuilderCard(t, ctx, editor, saved.ID)) {
		t.Fatal("понижение версии изменило сохранённую карточку")
	}
}

func testBuilderExtendedEdits(t *testing.T, ctx context.Context, editor questionAdmin, card testCard) {
	save := func(delta int64) {
		t.Helper()
		saved := putBuilderCard(t, ctx, editor, card)
		if saved.Revision != card.Revision+delta || saved.UpdatedBy == nil || *saved.UpdatedBy != editor.login {
			t.Fatalf("прирост редакции %d вместо %d, редактор %v", saved.Revision-card.Revision, delta, saved.UpdatedBy)
		}
		card = saved
	}
	*card.PassingPoints, *card.Sections[0].PassingPoints = "99999999999999.9999", "90071992547409.9998"
	save(2)
	checkBuilderJSON(t, card.PassingPoints, "99999999999999.9999")
	checkBuilderJSON(t, card.Sections[0].PassingPoints, "90071992547409.9998")
	*card.Sections[0].Items[0].MaxAnswerAttempts = 2
	save(1)
	moved, other := card.Sections[0].Items[0], card.Sections[0].Items[1]
	card.Sections[0].Items = card.Sections[0].Items[1:]
	card.Sections = append(card.Sections, testSection{
		ID: creationID("section", card.ID, "second").String(), Name: "Второй", SortOrder: 2,
		SelectionMode: "all", OrderMode: "sequential", Data: testSectionData{SchemaVersion: 1}, Items: []testItem{moved},
	})
	save(2)
	checkBuilderJSON(t, card.Sections[1].Items[0].MaxAnswerAttempts, "2")
	card.Sections[0].Items[0].QuestionID, card.Sections[1].Items[0].QuestionID = moved.QuestionID, other.QuestionID
	save(4)
	a, b := card.Sections[0].Items[0], card.Sections[1].Items[0]
	if a.ID != other.ID || a.MaxAnswerAttempts != nil || b.ID != moved.ID || b.QuestionID != other.QuestionID {
		t.Fatal("обмен вопросов изменил настройки размещений")
	}
	checkBuilderJSON(t, a.DefaultMaxAnswerAttempts, "5")
	checkBuilderJSON(t, b.DefaultMaxAnswerAttempts, "1")
	checkBuilderJSON(t, b.MaxAnswerAttempts, "2")
	checkBuilderJSON(t, b.Data, `{"schema_version":1,"extra":[12345678901234567]}`)
	card.Sections[1].Items[0].MaxAnswerAttempts = nil
	card.Data.PassingMode, card.PassingPoints = "none", nil
	card.Sections[0].Data.PassingMode, card.Sections[0].PassingPoints = "none", nil
	save(3)
	if !card.CanPublish || card.PassingPoints != nil || card.Sections[0].PassingPoints != nil ||
		card.Sections[1].Items[0].MaxAnswerAttempts != nil {
		t.Fatal("пороги или индивидуальный лимит не сброшены")
	}
}
