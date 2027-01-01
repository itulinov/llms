package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Сопоставляем целиком две совокупности, включая редакции, кратность и NULL.
// Представление округляет только две доли, остальные значения сравниваем точно.
func checkQuestionView(t *testing.T, c analyticsClient, pool *pgxpool.Pool) {
	t.Helper()
	var issued int
	if err := pool.QueryRow(c.ctx, "SELECT coalesce(sum(issued_count),0) FROM v_test_question_statistics").Scan(&issued); err != nil {
		t.Fatal(err)
	}
	in := analyticsReportRequest(analyticsQuestions)
	page := c.page(t, in, issued)
	if page.GroupBy != "question" || page.AttemptScope != "credited" || int64(len(page.Items)) != page.Total || page.Total == 0 {
		t.Fatal("для сверки нужна полная непустая выборка по редакциям засчитанных попыток")
	}
	checkAttemptRows(t, c.ctx, pool, `WITH report AS (
		SELECT (g#>>'{selection,question_id}')::uuid, (g#>>'{selection,question_revision}')::bigint,
			(m->>'issued')::bigint, (m->>'opened')::bigint, (m->>'answered')::bigint,
			(m->>'skipped')::bigint, (m->>'opened_skipped')::bigint, (m->>'not_opened')::bigint,
			(m->>'correct')::bigint, round((m->>'correct_total_rate')::numeric,2),
			round((m->>'correct_answered_rate')::numeric,2)
		FROM jsonb_array_elements($1::jsonb) g CROSS JOIN LATERAL (
			SELECT jsonb_object_agg(entry->>'id',entry->'value') m FROM jsonb_array_elements(g->'metrics') entry
		) metrics
	) SELECT NOT EXISTS (
		(TABLE report EXCEPT ALL TABLE v_test_question_statistics)
		UNION ALL (TABLE v_test_question_statistics EXCEPT ALL TABLE report)
	)`, builderJSON(t, page.Items))
}

func testAnalyticsQuestions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		page := c.page(t, analyticsGrouped(analyticsQuestions, answerID1), 0)
		if page.Total != 0 || len(page.Items) != 0 || len(page.Totals) != len(questionMetrics) {
			t.Fatal("ожидались только итоговые показатели")
		}
		checkAnalyticsRate(t, page.Totals, "difficulty", 0, 0, "")
		checkResultValues(t, page.Totals, 0, "percent", map[analyticsMetricID]string{"weighted_percent": ""})
		checkResultValues(t, page.Totals, 0, "seconds", map[analyticsMetricID]string{"average_answer_duration": ""})
	})
	t.Run("Selection", func(t *testing.T) {
		s := variantSnapshotV3(t, true)
		s.Sections = s.Sections[:1]
		s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
		p := db.assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, answerStep(wrongChoice))
		p.send(t, answerStep(rightChoice))
		p.send(t, finishStep("null"))
		in := analyticsGrouped(analyticsQuestions, p.testID)
		c.page(t, in, 0)
		p.connect(pool, rotateVariant)
		p.send(t, attemptCommand{action: nextAttempt})
		p.send(t, moveStep(2, "null"))
		p.send(t, answerStep(wrongChoice))
		p.send(t, finishStep("null"))

		before := p.history(t)
		items := s.Sections[0].Items
		in.Sort = &analyticsSort{"difficulty", "desc"}
		page := c.page(t, in, 2)
		if page.Total != 2 || page.Items[0].Selection.QuestionID != items[0].QuestionID ||
			page.Items[1].Selection.QuestionID != items[1].QuestionID {
			t.Fatal("состав зачёта не совпадает с первой выдачей")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"answered": 1, "correct": 1, "incorrect": 0, "skipped": 1})
		checkAnalyticsRate(t, page.Items[1].Metrics, "difficulty", 0, 0, "")
		in.AttemptScope = "all_completed"
		page = c.page(t, in, 4)
		if page.Total != 3 || page.Items[0].Selection.QuestionID != items[0].QuestionID {
			t.Fatal("не учтена повторная выборка")
		}
		checkAnalyticsRate(t, page.Totals, "difficulty", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "correct_total_rate", 1, 4, "25")
		in.Limit, in.Offset = 1, 1
		next := c.page(t, in, 4)
		if next.Total != 3 || !reflect.DeepEqual(next.Items, page.Items[1:2]) || !reflect.DeepEqual(next.Totals, page.Totals) {
			t.Fatal("страница изменила порядок или итог")
		}
		in.Offset, in.Filters.MinSample = 0, 2
		in.Filters.Difficulty = &analyticsRange{Min: analyticsPtr(testNumber("50")), Max: analyticsPtr(testNumber("50"))}
		if got := c.page(t, in, 2); got.Total != 1 || !reflect.DeepEqual(got.Items[0], page.Items[0]) {
			t.Fatal("размер выборки и сложность нужно проверять после группировки")
		}
		in.Filters.MinSample = 3
		c.page(t, in, 0)
		in.Filters.MinSample, in.Filters.Difficulty.Max = 0, analyticsPtr(testNumber("100"))
		in.Filters.Difficulty.Min = analyticsPtr(testNumber("50.01"))
		c.page(t, in, 0)
		in.Filters.Difficulty, in.Sort = nil, nil
		in.Filters.Percent = &analyticsRange{Min: analyticsPtr(testNumber("1"))}
		in.Filters.Credited = analyticsPtr(false)
		in.Filters.ItemIDs = []string{items[0].ID}
		in.Filters.Correctness = []string{"correct"}
		c.page(t, in, 0)
		in.Filters.Correctness = []string{"incorrect"}
		page = c.page(t, in, 1)
		checkHiddenRate(t, page, "difficulty")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"incorrect": 1, "sample_size": 1})
		if before != p.history(t) {
			t.Fatal("аналитика изменила историю")
		}
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		in = analyticsGrouped(analyticsQuestions, p.testID)
		c.page(t, in, 0)
		in.AttemptScope = "all_completed"
		if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"invalidated", 4}) {
			t.Fatal("аннулирование должно исключить четыре выдачи")
		}
		in.Period.Basis = "invalidated_at"
		c.page(t, in, 4)
		in.Period.Basis = "assigned_at"
		in.Filters.QuestionTypes = []string{string(items[0].Question.Type)}
		if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"invalidated", 2}) {
			t.Fatal("число исключений должно учитывать фильтр по типу вопроса")
		}
	})
	t.Run("Timeout", func(t *testing.T) {
		s := storedSnapshot(t, 2)
		first := &s.Sections[0].Items[0]
		first.Question.Data.Settings.TimeLimitSeconds = analyticsPtr(5)
		first.Question.Data.Settings.MaxAttempts = 2
		p := db.assign(t, s, assignmentPeriod{TimeLimitSeconds: analyticsPtr(10)})
		start := p.send(t, attemptCommand{action: startAttempt})
		p.now = p.now.Add(time.Second + time.Microsecond)
		p.send(t, answerStep(rightChoice))
		p.now = start.TestDeadline.Add(time.Minute)
		p.read(t)
		in := analyticsGrouped(analyticsQuestions, p.testID)
		in.Period = &analyticsPeriod{"event", *start.TestDeadline, start.TestDeadline.Add(time.Microsecond)}
		page := c.page(t, in, 6)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"opened": 1, "not_opened": 5, "answered": 1, "time_expired": 1, "correct": 1})
		checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{"average_answer_duration": "1.000001"})
		if findAnalyticsMetric(t, page.Totals, "issued").Basis != "finished_at" {
			t.Fatal("основание периода должно соответствовать завершению назначения")
		}
		in.Filters.QuestionTypes = []string{string(first.Question.Type)}
		in.Filters.SectionIDs = []string{s.Sections[0].ID}
		page = c.page(t, in, 1)
		checkAnalyticsRate(t, page.Totals, "time_expired_rate", 1, 1, "100")
		in.Filters.TimeExpired = analyticsPtr(true)
		checkHiddenRate(t, c.page(t, in, 1), "time_expired_rate")
		in.Filters.NotOpened = analyticsPtr(true)
		c.page(t, in, 0)
	})
	t.Run("Clear", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := db.assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		for _, answer := range []string{wrongChoice, rightChoice} {
			p.send(t, moveStep(2, answer))
			p.send(t, moveStep(1, "null"))
		}
		p.send(t, finishStep("null"))
		in := analyticsGrouped(analyticsQuestions, p.testID)
		page := c.page(t, in, 3)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"cleared": 1, "skipped": 3, "opened_skipped": 2, "not_opened": 1, "answered": 0,
		})
		checkAnalyticsRate(t, page.Totals, "difficulty", 0, 0, "")
		in.Filters.Cleared = analyticsPtr(true)
		page = c.page(t, in, 1)
		checkHiddenRate(t, page, "answered_rate")
		if page.Items[0].Selection.QuestionID != s.Sections[0].Items[0].QuestionID {
			t.Fatal("последнее событие очистки потеряло связь с вопросом")
		}
		in.Filters.Cleared = analyticsPtr(false)
		in.Filters.NotOpened = analyticsPtr(false)
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"opened_skipped": 1})
	})
	t.Run("Publications", func(t *testing.T) { testQuestionPublications(t, c, db) })
	t.Run("LabelPage", func(t *testing.T) { testQuestionLabelPage(t, c, db) })
	t.Run("Revisions", func(t *testing.T) {
		in := analyticsGrouped(analyticsQuestions, testAnalyticsTransfer(t, db))
		page := c.page(t, in, 10)
		if page.Total != 2 || page.Items[0].Selection.QuestionID != page.Items[1].Selection.QuestionID ||
			page.Items[0].Selection.QuestionRevision+1 != page.Items[1].Selection.QuestionRevision ||
			page.Items[1].QuestionContent == nil || *page.Items[1].QuestionContent != "Новая редакция" ||
			!page.Items[0].SmallSample || !page.Items[1].SmallSample || len(page.Warnings) == 0 {
			t.Fatal("потеряны редакции, формулировки или предупреждения малых групп")
		}
		checkAnalyticsRate(t, page.Totals, "difficulty", 8, 10, "80")
		in.Filters.QuestionIDs = []string{page.Items[0].Selection.QuestionID}
		in.Filters.QuestionRevision = page.Items[1].Selection.QuestionRevision
		checkAnalyticsCounts(t, c.page(t, in, 9).Totals, map[analyticsMetricID]int{"incorrect": 8})
		in.Filters.MinSample = 10
		c.page(t, in, 0)
	})
	t.Run("View", func(t *testing.T) {
		p := db.readmePlayer(t, false)
		in := analyticsGrouped(analyticsQuestions, p.testID)
		credited := c.page(t, in, 1)
		checkAnalyticsRate(t, credited.Totals, "difficulty", 0, 1, "0")
		in.AttemptScope = "all_completed"
		all := c.page(t, in, 2)
		checkAnalyticsRate(t, all.Totals, "difficulty", 1, 2, "50")
		checkQuestionView(t, c, pool)
	})
	t.Run("InvalidData", func(t *testing.T) {
		p := db.assign(t, analyticsSingle(t), assignmentPeriod{})
		start := p.send(t, attemptCommand{action: startAttempt})
		p.exec(t, `CREATE FUNCTION change_question_revision() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN NEW.question_revision := NEW.question_revision+1; RETURN NEW; END; $$;
			CREATE TRIGGER z_change_revision BEFORE UPDATE ON test_assignment_answers
			FOR EACH ROW EXECUTE FUNCTION change_question_revision()`)
		defer p.exec(t, "DROP TRIGGER z_change_revision ON test_assignment_answers; DROP FUNCTION change_question_revision()")
		p.send(t, finishStep(rightChoice))
		in := analyticsGrouped(analyticsQuestions, p.testID)
		in.Offset = 50
		w := c.request(c.ctx, "POST", analyticsReportPath, builderJSON(t, in))
		problem := questionResult[analyticsError](t, w, 500)
		if problem.Code != analyticsInvalidData || strings.Contains(w.Body.String(), start.State.Question.ItemID) {
			t.Fatal("небезопасная обработка несовпадения с публикацией", w.Body)
		}
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"invalidated", 1}) {
			t.Fatal("аннулированный результат должен учитываться только в исключениях")
		}
	})
}

func testQuestionLabelPage(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	item := &s.Sections[0].Items[0]
	title, content := strings.Repeat("Б", 4096), strings.Repeat("Текст", 2048)
	item.Question.Title, item.Question.Content = title, &content
	for i := 1; i <= 3; i++ {
		s.Test.Revision++
		if i == 3 {
			item.QuestionRevision++
			item.Question.Revision = item.QuestionRevision
			item.Question.Title, item.Question.Content = "А", ptr("Другая редакция")
		}
		startResultPlayer(t, f, f.publish(t, s, i), f.now).send(t, finishStep(rightChoice))
	}
	in := analyticsGrouped(analyticsQuestions, f.testID)
	in.Limit, in.Offset, in.Sort = 1, 1, &analyticsSort{"name", "asc"}
	page := c.page(t, in, 3)
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].Label != title ||
		page.Items[0].QuestionContent == nil || *page.Items[0].QuestionContent != content {
		t.Fatal("после сортировки по заголовку потерян текст выбранной редакции")
	}
	in.Filters.QuestionIDs = []string{item.QuestionID}
	in.Filters.QuestionRevision = item.QuestionRevision - 1
	in.AttemptScope = "credited"
	reader := newAnalyticsReader(newAssignmentStore(db.pool))
	for _, report := range []analyticsReport{analyticsQuestions, analyticsEvents, analyticsDistribution} {
		in.Report = report
		err := reader.read(c.ctx, func(ctx context.Context, s analyticsSnapshot) error {
			w := analyticsWhere{args: pgx.NamedArgs{"at": s.at, "validity": ""}}
			source, err := w.source(in, in.basis())
			if err != nil {
				return err
			}
			catalog, err := s.questionLabels(ctx, source, w.args, in)
			if err != nil {
				return err
			}
			if size := len(builderJSON(t, catalog.labels)); len(catalog.labels) != 2 || size > 1024 {
				t.Errorf("%s: для двух ключей размещений в PostgreSQL передаётся %d байт", report, size)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func testQuestionPublications(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	item := &s.Sections[0].Items[0]
	var ids []string
	for i, points := range []testNumber{"1.25", "3.75"} {
		s.Test.Revision++
		item.Points, item.EffectivePoints, item.PointsSource = &points, questionPoints(points), "test"
		v := f.publish(t, s, i+1)
		ids = append(ids, v.ID)
		for range 5 {
			startResultPlayer(t, f, v, f.now).send(t, finishStep([]string{rightChoice, wrongChoice}[i]))
		}
	}
	in := analyticsGrouped(analyticsQuestions, f.testID)
	page := c.page(t, in, 10)
	if page.Total != 1 || page.Items[0].SmallSample || page.Items[0].Incomplete || len(page.Warnings) > 0 {
		t.Fatal("редакция с десятью оценками должна образовать одну полную группу")
	}
	checkAnalyticsRate(t, page.Totals, "difficulty", 5, 10, "50")
	checkResultValues(t, page.Totals, 10, "points", map[analyticsMetricID]string{"average_score": "0.625"})
	checkResultValues(t, page.Totals, 10, "percent", map[analyticsMetricID]string{"weighted_percent": "25"})
	in.GroupBy, in.Sort = "placement", &analyticsSort{"difficulty", "asc"}
	page = c.page(t, in, 10)
	if page.Total != 2 {
		t.Fatal("одинаковые UUID размещений разных публикаций объединены")
	}
	for i, g := range page.Items {
		key := g.Selection
		if key.TestVersionID != ids[i] || key.SectionID != s.Sections[0].ID || key.ItemID != item.ID ||
			key.MaxScore == nil || *key.MaxScore != []testNumber{"1.25", "3.75"}[i] ||
			g.TestID != f.testID || g.Version != i+1 || g.SectionName != s.Sections[0].Name ||
			g.QuestionType != item.Question.Type || g.QuestionID != item.QuestionID ||
			g.QuestionRevision != item.QuestionRevision || g.Label != item.Question.Title || !g.SmallSample {
			t.Fatalf("нарушена историческая принадлежность размещения: %s", builderJSON(t, g))
		}
	}
	in.Filters.MinSample = 6
	c.page(t, in, 0)
	in.Filters.MinSample = 5
	in.Filters.Difficulty = &analyticsRange{Max: analyticsPtr(testNumber("0"))}
	page = c.page(t, in, 5)
	checkAnalyticsRate(t, page.Totals, "difficulty", 0, 5, "0")
	in.Offset = 1
	if after := c.page(t, in, 5); after.Total != 1 || len(after.Items) != 0 || !reflect.DeepEqual(after.Totals, page.Totals) {
		t.Fatal("за последней страницей потерян отфильтрованный итог")
	}
}

func testAnalyticsLegacyQuestions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	testAnalyticsLegacy(t, ctx, pool)
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	checkQuestionView(t, c, pool)
	in := analyticsReportRequest(analyticsQuestions)
	in.Filters.Legacy = analyticsPtr(true)
	in.Sort = &analyticsSort{"name", "asc"}
	page := c.page(t, in, 15)
	if page.Total != 3 || page.Items[0].Label != "Вопрос 1" || !page.Items[0].Incomplete || len(page.Warnings) == 0 {
		t.Fatal("ожидались три исторические редакции и предупреждение")
	}
	m := page.Items[0].Metrics
	checkAnalyticsCounts(t, m, map[analyticsMetricID]int{"issued": 5, "opened": 4, "answered": 3, "skipped": 2,
		"opened_skipped": 1, "not_opened": 1, "correct": 1, "incorrect": 1, "ungraded": 1, "sample_size": 2})
	checkAnalyticsRate(t, m, "answered_rate", 3, 5, "60")
	checkAnalyticsRate(t, m, "correct_total_rate", 1, 5, "20")
	checkAnalyticsRate(t, m, "correct_answered_rate", 1, 3, "33.3333333333333333")
	checkAnalyticsRate(t, m, "correct_graded_rate", 1, 2, "50")
	checkAnalyticsRate(t, m, "difficulty", 1, 2, "50")
	checkAnalyticsRate(t, m, "skipped_rate", 2, 5, "40")
	checkAnalyticsRate(t, m, "not_opened_rate", 1, 5, "20")
	checkResultValues(t, m, 4, "points", map[analyticsMetricID]string{"average_score": "0.3125"})
	checkResultValues(t, m, 4, "percent", map[analyticsMetricID]string{"weighted_percent": "25"})
	checkResultValues(t, m, 2, "seconds", map[analyticsMetricID]string{"average_answer_duration": "10"})
	if findAnalyticsMetric(t, m, "average_score").Excluded != 1 || findAnalyticsMetric(t, m, "average_answer_duration").Excluded != 3 ||
		!slices.Contains(page.Excluded, analyticsExclusion{"ungraded", 1}) ||
		!slices.Contains(page.Excluded, analyticsExclusion{"missing_score", 1}) ||
		!slices.Contains(page.Excluded, analyticsExclusion{"missing_answer_time", 1}) {
		t.Fatal("неизвестная оценка, балл и время должны учитываться отдельно", page.Excluded)
	}
	in.Filters.MinSample = 2
	qualified := c.page(t, in, 5)
	if qualified.Total != 1 || !reflect.DeepEqual(qualified.Totals, m) {
		t.Fatal("после фильтра по числу оценок группа должна сохранить пропуски и ответ без оценки")
	}
	in.Filters.MinSample = 0
	in.Filters.Validity = "expired"
	c.page(t, in, 3)
	in.Filters.Validity = "current"
	c.page(t, in, 12)
	in.Filters.Validity = ""
	in.Filters.Correctness = []string{"ungraded"}
	page = c.page(t, in, 1)
	checkResultValues(t, page.Totals, 0, "points", map[analyticsMetricID]string{"average_score": ""})
	checkResultValues(t, page.Totals, 0, "percent", map[analyticsMetricID]string{"weighted_percent": ""})
	checkResultValues(t, page.Totals, 0, "seconds", map[analyticsMetricID]string{"average_answer_duration": ""})
	in.Filters.Correctness, in.Filters.Validity = nil, "invalidated"
	c.page(t, in, 3)
	// Одна публикация встречается в попытках, закрытых до переноса и после.
	var id, owner string
	var end time.Time
	err := pool.QueryRow(ctx, `SELECT id::text,collaborator_id::text,next_timeout_at FROM test_assignments WHERE assignment_key='active'`).Scan(&id, &owner, &end)
	if err != nil {
		t.Fatal(err)
	}
	store := pgAttemptStore{pool: pool, now: func() time.Time { return end }}
	if _, err := store.state(ctx, owner, id); err != nil {
		t.Fatal(err)
	}
	in.Filters.Validity = ""
	c.page(t, in, 18)
	checkQuestionView(t, c, pool)
}
