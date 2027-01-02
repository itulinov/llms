package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsSections(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		page := c.page(t, analyticsGrouped(analyticsSections, answerID1), 0)
		if page.Total != 0 || page.GroupBy != "section" || page.AttemptScope != "credited" || len(page.Items) != 0 {
			t.Fatal("ожидалась пустая выборка разделов зачёта")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"issued": 0, "answered": 0, "opened": 0, "not_opened": 0})
		checkAnalyticsRate(t, page.Totals, "answered_rate", 0, 0, "")
		checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 0, "")
		checkResultValues(t, page.Totals, 0, "seconds", map[analyticsMetricID]string{"average_duration": "", "median_duration": ""})
	})
	t.Run("Thresholds", func(t *testing.T) { testSectionThresholds(t, c, db, admin) })
	t.Run("Selection", func(t *testing.T) {
		s := variantSnapshotV3(t, false)
		s.Sections = s.Sections[:1]
		s.Sections[0].OrderMode = "sequential"
		s.Test.Data.PassingMode, s.Test.PassingPercent = "none", nil
		s.Test.Data.Attempts.Limit, s.Test.Data.RequireAllSections = 1, true
		p := db.assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, answerStep(rightChoice))
		p.send(t, finishStep("null"))
		detail := admin.attempt(t, admin.attempts(t, p.id, "", 1, 1)[0])
		if detail.IsPassed == nil || !*detail.IsPassed || detail.IssuedCount != 2 {
			t.Fatal("ожидался зачёт по порогу раздела с двумя вопросами из трёх")
		}
		in := analyticsGrouped(analyticsSections, p.testID)
		page := c.page(t, in, 1)
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 1, "100")
		checkAnalyticsRate(t, page.Totals, "answered_rate", 1, 2, "50")
		in.Filters.ItemIDs = []string{s.Sections[0].Items[2].ID}
		c.page(t, in, 0)
	})
	t.Run("Timeout", func(t *testing.T) {
		s := storedSnapshot(t, 2)
		s.Sections[0].Items[0].Question.Data.Settings.MaxAttempts = 2
		p := db.assign(t, s, assignmentPeriod{TimeLimitSeconds: analyticsPtr(10)})
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, answerStep(wrongChoice))
		p.now = p.now.Add(time.Minute)
		p.read(t)
		in := analyticsGrouped(analyticsSections, p.testID)
		in.Sort = &analyticsSort{"average_duration", "asc"}
		page := c.page(t, in, 2)
		if page.Total != 2 || page.Items[1].Selection.SectionID != s.Sections[1].ID {
			t.Fatal("неоткрытый раздел должен оставаться последним")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"opened": 1, "not_opened": 1, "diagnostic": 1, "answered": 1})
		checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{"average_duration": "10", "total_duration": "10"})
		if findAnalyticsMetric(t, page.Totals, "average_duration").Excluded != 1 ||
			findAnalyticsMetric(t, page.Totals, "passed_rate").Excluded != 1 ||
			!slices.Contains(page.Excluded, analyticsExclusion{"not_opened", 1}) ||
			!slices.Contains(page.Excluded, analyticsExclusion{"diagnostic", 1}) {
			t.Fatal("время и успешность должны учитывать разные исключения", page.Excluded)
		}
		part := page.Items[1].Metrics
		checkAnalyticsCounts(t, part, map[analyticsMetricID]int{"issued": 3, "answered": 0, "opened": 0, "not_opened": 1})
		checkAnalyticsRate(t, part, "answered_rate", 0, 3, "0")
		checkAnalyticsRate(t, part, "passed_rate", 0, 0, "")
		checkResultValues(t, part, 1, "points", map[analyticsMetricID]string{"average_score": "0", "average_max_score": "29.6295"})
		checkResultValues(t, part, 0, "seconds", map[analyticsMetricID]string{"average_duration": "", "total_duration": ""})
		in.Sort.Direction = "desc"
		if c.page(t, in, 2).Items[1].Selection.SectionID != s.Sections[1].ID {
			t.Fatal("при обратной сортировке неизвестная длительность должна идти последней")
		}
		in.Filters.SectionIDs = []string{s.Sections[1].ID}
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"not_opened": 1, "issued": 3})
	})
	t.Run("Publications", func(t *testing.T) {
		ids := testAnalyticsScores(t, db)
		in := analyticsReportRequest(analyticsSections)
		in.Filters.TestVersionIDs = ids
		in.Sort = &analyticsSort{"average_score", "desc"}
		page := c.page(t, in, 6)
		if page.Total != 4 || len(page.Items) != 4 || len(page.Warnings) == 0 {
			t.Fatal("потеряна публикация или предупреждение о разных максимумах")
		}
		checkResultValues(t, page.Totals, 6, "percent", map[analyticsMetricID]string{"average_percent": "84.1666666666666667"})
		for i, id := range ids {
			j := slices.IndexFunc(page.Items, func(g analyticsGroup) bool { return g.Selection.TestVersionID == id })
			if j < 0 || page.Items[j].Version != i+1 || page.Items[j].TestID == "" {
				t.Fatalf("нет ключа публикации %d", i+1)
			}
		}
		in.Filters.TestVersionIDs = ids[3:]
		part := c.page(t, in, 3)
		checkAnalyticsCounts(t, part.Totals, map[analyticsMetricID]int{"sections": 3, "diagnostic": 3, "opened": 3})
		checkAnalyticsRate(t, part.Totals, "passed_rate", 0, 0, "")
		checkResultValues(t, part.Totals, 3, "seconds", map[analyticsMetricID]string{"average_duration": "0"})
	})
	t.Run("Attempts", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: "best", AllowAfterPass: true}
		p := db.assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, finishStep(rightChoice))
		in := analyticsGrouped(analyticsSections, p.testID)
		c.page(t, in, 0)
		p.send(t, attemptCommand{action: nextAttempt})
		p.send(t, finishStep(wrongChoice))
		checkAnalyticsRate(t, c.page(t, in, 1).Totals, "passed_rate", 1, 1, "100")
		in.AttemptScope = "all_completed"
		checkAnalyticsRate(t, c.page(t, in, 2).Totals, "passed_rate", 1, 2, "50")
		in.Filters.Percent = &analyticsRange{Min: analyticsPtr(testNumber("100"))}
		in.Filters.Credited = analyticsPtr(false)
		in.Filters.Correctness = []string{"correct"}
		c.page(t, in, 0)
		in.Filters.Correctness = []string{"incorrect"}
		page := c.page(t, in, 1)
		checkHiddenRate(t, page, "answered_rate")
		checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 1, "0")
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"invalidated", 1}) {
			t.Fatal("нет исключения для аннулированной попытки")
		}
		in.Period.Basis = "invalidated_at"
		c.page(t, in, 1)
	})
	t.Run("InvalidData", func(t *testing.T) { testInvalidSectionReport(t, c, db) })
}

// Один и тот же округлённый процент даёт разные исходы. Условие всех
// разделов меняет итог теста, но сохраняет собственный исход каждого раздела.
func testSectionThresholds(t *testing.T, c analyticsClient, db portalPlayDB, admin resultReader) {
	s := storedSnapshot(t, 3)
	s.Test.Data.Attempts.Limit = 1
	s.Test.Data.PassingMode, s.Test.PassingPercent, s.Test.PassingPoints = "points", nil, analyticsPtr(testNumber("5"))
	s.Sections[0].PassingPercent = analyticsPtr(testNumber("50"))
	b := &s.Sections[1]
	b.Data.SchemaVersion, b.Data.PassingMode, b.PassingPoints = 2, "points", analyticsPtr(testNumber("2.5001"))
	for i, costs := range [][]testNumber{{"2.4999", "2.5001"}, {"2.5001", "2.4999"}} {
		s.Sections[i].Items = s.Sections[i].Items[:2]
		for j, cost := range costs {
			item := &s.Sections[i].Items[j]
			item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
		}
	}
	p := db.assign(t, s, assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	p.now = p.now.Add(time.Second + time.Microsecond)
	p.send(t, answerStep(rightChoice))
	p.send(t, sectionStep("null"))
	p.now = p.now.Add(3 * time.Second)
	// Порядок итогов отличается от фактической последовательности открытия.
	changeSectionData(t, p, `jsonb_set(NEW.data,'{results}',
		jsonb_build_array(NEW.data#>'{results,1}',NEW.data#>'{results,0}'))`)
	p.send(t, finishStep(`{"value":-50}`))
	detail := admin.attempt(t, admin.attempts(t, p.id, "", 1, 1)[0])
	if !detail.RequireAllSections || detail.IsPassed == nil || *detail.IsPassed {
		t.Fatal("ожидался незачёт по первому разделу")
	}
	in := analyticsGrouped(analyticsSections, p.testID)
	in.Period = &analyticsPeriod{"event", p.now, p.now.Add(time.Microsecond)}
	in.Sort = &analyticsSort{"average_score", "asc"}
	before := p.history(t)
	page := c.page(t, in, 2)
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatal("ожидались оба раздела")
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"passed": 1, "failed": 1, "issued": 4, "answered": 2})
	checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
	checkAnalyticsRate(t, page.Totals, "answered_rate", 2, 4, "50")
	checkResultValues(t, page.Totals, 2, "seconds", map[analyticsMetricID]string{"average_duration": "2.0000005", "p90_duration": "3", "median_duration": "1.000001"})
	for i, g := range page.Items {
		part := detail.Sections[i]
		if g.Selection.SectionID != part.SectionID || g.Label != part.Name || g.Selection.TestVersionID != p.version.TestVersionID ||
			findAnalyticsMetric(t, g.Metrics, "sections").Basis != "finished_at" {
			t.Fatal("потеряна связь с публикацией или основание периода", g.Selection)
		}
		checkResultValues(t, g.Metrics, 1, "points", map[analyticsMetricID]string{"average_score": string(part.Score), "average_max_score": "5"})
		checkResultValues(t, g.Metrics, 1, "percent", map[analyticsMetricID]string{"average_percent": "50"})
		checkResultValues(t, g.Metrics, 1, "seconds", map[analyticsMetricID]string{"average_duration": []string{"1.000001", "3"}[i]})
		checkAnalyticsRate(t, g.Metrics, "passed_rate", i, 1, []string{"0", "100"}[i])
	}
	in.Limit, in.Offset = 1, 1
	next := c.page(t, in, 2)
	if next.Total != 2 || !reflect.DeepEqual(next.Items, page.Items[1:]) || !reflect.DeepEqual(next.Totals, page.Totals) {
		t.Fatal("пагинация изменила итог")
	}
	in.Offset = 0
	in.Sort = &analyticsSort{"name", "asc"}
	in.Filters.ItemIDs = []string{s.Sections[0].Items[0].ID}
	in.Filters.QuestionTypes = []string{"multiple_choice"}
	in.Filters.Cleared = analyticsPtr(false)
	filtered := c.page(t, in, 1)
	checkAnalyticsCounts(t, filtered.Totals, map[analyticsMetricID]int{"issued": 2, "answered": 1})
	in.Filters.Skipped = analyticsPtr(true)
	c.page(t, in, 0)
	if p.history(t) != before {
		t.Fatal("чтение изменило историю")
	}
}

func changeSectionData(t *testing.T, p *portalPlaySession, change string) {
	t.Helper()
	p.exec(t, `CREATE FUNCTION change_section_data() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN NEW.data := `+change+`; RETURN NEW; END; $$;
		CREATE TRIGGER z_change_section_data BEFORE UPDATE ON test_assignment_attempts
		FOR EACH ROW WHEN (NEW.status='completed') EXECUTE FUNCTION change_section_data()`)
	t.Cleanup(func() {
		p.exec(t, "DROP TRIGGER z_change_section_data ON test_assignment_attempts; DROP FUNCTION change_section_data()")
	})
}

func testInvalidSectionReport(t *testing.T, c analyticsClient, db portalPlayDB) {
	for name, change := range map[string]string{
		"UUID":    `jsonb_set(NEW.data,'{results,0,section_id}',to_jsonb(gen_random_uuid()))`,
		"Score":   `jsonb_set(NEW.data,'{results,0,score}','0')`,
		"Maximum": `jsonb_set(NEW.data,'{results,0,max_score}',to_jsonb(NEW.max_score+0.0001))`,
		"Time":    `jsonb_set(NEW.data,'{sections,0,started_at}',to_jsonb(NEW.started_at+interval '1 second'))`,
		"Legacy":  `'{"schema_version":1,"legacy":true}'::jsonb`,
	} {
		t.Run(name, func(t *testing.T) {
			s := analyticsSingle(t)
			p := db.assign(t, s, assignmentPeriod{})
			p.send(t, attemptCommand{action: startAttempt})
			changeSectionData(t, p, change)
			p.send(t, finishStep(rightChoice))
			in := analyticsGrouped(analyticsSections, p.testID)
			in.Offset = 50
			before := p.history(t)
			w := c.request(c.ctx, "POST", analyticsReportPath, builderJSON(t, in))
			problem := questionResult[analyticsError](t, w, 500)
			if problem.Code != analyticsInvalidData || strings.Contains(w.Body.String(), s.Sections[0].ID) || before != p.history(t) {
				t.Fatal("небезопасная обработка повреждённого документа", w.Body)
			}
			in.Report = analyticsResults
			c.page(t, in, 1)
		})
	}
}

func testAnalyticsLegacySections(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	in := analyticsReportRequest(analyticsSections)
	in.Filters.Legacy = analyticsPtr(true)
	page := c.page(t, in, 0)
	if page.Total != 0 || !slices.Contains(page.Excluded, analyticsExclusion{"legacy_missing_sections", 2}) ||
		!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 1}) {
		t.Fatal("попытки без итогов разделов должны быть исключены", page.Excluded)
	}
	in.Filters.Validity = "invalidated"
	if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"legacy_missing_sections", 1}) {
		t.Fatal("нет исключённой попытки до 013 в режиме аннулирований")
	}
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
	page = c.page(t, in, 1)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"issued": 3, "answered": 1, "opened": 1})
	if findAnalyticsMetric(t, page.Totals, "average_score").Excluded != 2 || page.Total != 1 {
		t.Fatal("продолженная после 013 попытка должна учитываться отдельно от двух закрытых")
	}
	in.Filters.Legacy = analyticsPtr(false)
	c.page(t, in, 0)
}
