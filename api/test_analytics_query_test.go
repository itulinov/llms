package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func analyticsPtr[T any](v T) *T { return &v }

func analyticsReportRequest(report analyticsReport) analyticsRequest {
	return analyticsRequest{
		Report: report, Timezone: "UTC",
		Period: &analyticsPeriod{Basis: "assigned_at",
			From: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
			To:   time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
}

type analyticsClient struct {
	questionAdmin
	ctx context.Context
}

func (c analyticsClient) page(t *testing.T, in analyticsRequest, records int) analyticsResponse[analyticsGroup] {
	t.Helper()
	w := c.request(c.ctx, "POST", analyticsReportPath, builderJSON(t, in))
	out := questionResult[analyticsResponse[analyticsGroup]](t, w, 200)
	checkBuilderJSON(t, out, w.Body.String())
	if out.Report != in.Report || out.ServerTime.IsZero() || out.Period == nil || *out.Period != *in.Period ||
		out.Timezone != in.Timezone || out.Items == nil || out.Warnings == nil || out.Excluded == nil {
		t.Fatalf("неполный ответ: %s", w.Body)
	}
	metric := analyticsMetricID("assigned")
	if in.Report == analyticsResults {
		metric = "results"
	} else if in.Report == analyticsAttempts {
		metric = "launches"
	} else if in.Report == analyticsSections {
		metric = "sections"
	} else if in.Report == analyticsQuestions {
		metric = "issued"
	} else if in.Report == analyticsDistribution {
		metric = "answered"
	} else if in.Report == analyticsEvents {
		metric = "submitted"
	}
	for _, m := range out.Totals {
		if m.ID == metric && m.Value != nil && string(*m.Value) == strconv.Itoa(records) {
			return out
		}
	}
	t.Fatalf("ожидалось %d записей для %s, получено %s", records, builderJSON(t, in), w.Body)
	return out
}

func testAnalyticsQuery(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	reader := analyticsClient{c.questionAdmin, ctx}
	reader.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		for _, report := range []analyticsReport{analyticsAssignments, analyticsResults} {
			page := reader.page(t, analyticsReportRequest(report), 0)
			if page.Total != 0 || len(page.Items) != 0 {
				t.Fatal(page)
			}
		}
	})
	t.Run("Snapshot", func(t *testing.T) { testAnalyticsSnapshot(t, db, reader) })
	t.Run("Common", func(t *testing.T) { testAnalyticsCommonFilters(t, db, reader) })
	t.Run("Dates", func(t *testing.T) { testAnalyticsDates(t, db, reader) })
	t.Run("Pages", func(t *testing.T) { testAnalyticsPages(t, db, reader) })
	t.Run("Attempts", func(t *testing.T) { testAnalyticsRelatedAttempts(t, db, reader) })
	t.Run("Questions", func(t *testing.T) { testAnalyticsRelatedQuestions(t, db, reader) })
	t.Run("Validity", func(t *testing.T) {
		p, _ := completedResult(t, db)
		in := analyticsReportRequest(analyticsResults)
		in.Filters.TestIDs = []string{p.testID}
		in.GroupBy = "validity"
		reader.page(t, in, 1)
		checkAssignmentChange(t, c.invalidate(t, p.id, p.id, p.out.Revision, "Неверная публикация"), p.id, p.out.Revision+1)
		reader.page(t, in, 0)
		in.Period.Basis = "invalidated_at"
		page := reader.page(t, in, 1)
		if page.Filters.Validity != "invalidated" || page.Items[0].Selection.Value != "invalidated" {
			t.Fatal(page)
		}
	})
}

func testAnalyticsSnapshot(t *testing.T, db portalPlayDB, c analyticsClient) {
	r := newAnalyticsReader(newAssignmentStore(db.pool))
	f := newPortalReader(t, db.ctx, db.pool)
	v := f.publish(t, analyticsSingle(t), 1)
	in := analyticsReportRequest(analyticsAssignments)
	in.Filters.TestIDs = []string{f.testID}
	err := r.read(db.ctx, func(ctx context.Context, s analyticsSnapshot) error {
		var ok bool
		if err := s.tx.QueryRow(ctx, `SELECT current_setting('transaction_read_only')='on'
			AND current_setting('transaction_isolation')='repeatable read'
			AND current_setting('plan_cache_mode')='force_custom_plan'
			AND current_setting('jit')='off'
			AND current_setting('statement_timeout')<>'0' AND transaction_timestamp()=$1`, s.at).Scan(&ok); err != nil || !ok {
			t.Fatalf("снимок: %v, %v", ok, err)
		}
		f.assign(t, v, f.now)
		var count int
		if err := s.tx.QueryRow(ctx, "SELECT count(*) FROM test_assignments WHERE test_id=$1", f.testID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("в старом снимке видно новое назначение: %d, %v", count, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c.page(t, in, 1)

	cancelCtx, cancel := context.WithCancel(db.ctx)
	defer cancel()
	err = r.read(cancelCtx, func(ctx context.Context, s analyticsSnapshot) error {
		cancel()
		_, err := s.tx.Exec(ctx, "SELECT 1")
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("отмена запроса не дошла до pgx: %v", err)
	}
	c.page(t, in, 1)
}

func testAnalyticsDates(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	v := f.publish(t, analyticsSingle(t), 1)
	from, due := f.now.Add(-time.Hour), f.now.Add(-time.Minute)
	a := f.assign(t, v, from)
	a.setWindow(t, db.ctx, db.pool, from, due, nil)
	in := analyticsReportRequest(analyticsAssignments)
	in.Filters = analyticsFilters{
		TestIDs: []string{f.testID}, DeadlinePolicies: []string{"soft"},
		AvailableFrom: &analyticsDateRange{From: &from, To: &due},
		DueAt:         &analyticsDateRange{From: &due}, HasDue: analyticsPtr(true),
		AfterDue: analyticsPtr(false), OverdueUnstarted: analyticsPtr(true),
	}
	in.Period.Basis = "due_at"
	c.page(t, in, 1)
	in.Filters.DueAt = &analyticsDateRange{To: &due}
	c.page(t, in, 0)
	a.checkUnstarted(t, db.ctx, db.pool)
}

func testAnalyticsCommonFilters(t *testing.T, db portalPlayDB, c analyticsClient) {
	p := db.player(t, analyticsSingle(t))
	org := p.insert(t, "INSERT INTO orgs(name) VALUES ('Филиал')")
	sub := p.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Сектор',$1)", org)
	const position = `INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)`
	pos := p.insert(t, position, sub, p.owner)
	a := assignmentAccepted(t, selfPost(t, p.client, p.testID, p.testID, 1)(db.ctx))
	p.open(t, a.AssignmentID)
	p.send(t, attemptCommand{action: startAttempt})
	next := p.insert(t, position, sub, p.owner)
	p.exec(t, "UPDATE collaborators SET main_position_id=$1 WHERE id=$2", next, p.owner)
	p.send(t, finishStep(rightChoice))
	v := testPublication{ID: p.version.TestVersionID}
	p.assign(t, v, p.now)
	analyticsPeer(t, p.portalReadFixture, 1).assign(t, v, p.now)

	in := analyticsReportRequest(analyticsAssignments)
	in.GroupBy = "issuance"
	in.Filters = analyticsFilters{
		TestIDs: []string{answerID1, p.testID, strings.ToUpper(p.testID)}, TestVersionIDs: []string{v.ID},
		CollaboratorIDs: []string{p.owner}, PositionIDs: []string{pos}, OrgIDs: []string{org}, SubdivisionIDs: []string{sub},
		StaffSources: []string{"snapshot"}, CreationOperationIDs: []string{a.OperationID},
		SourceTypes: []string{"self"}, CreationMethods: []string{"self"}, CreationActions: []string{"self_assign"},
		Issuance: []string{"primary"}, Statuses: []string{"completed"}, Started: analyticsPtr(true), Active: analyticsPtr(false),
	}
	page := c.page(t, in, 1)
	if len(page.Filters.TestIDs) != 2 || page.Items[0].Selection.Value != "primary" {
		t.Fatal(page)
	}
	in.Filters.PositionIDs = []string{next}
	c.page(t, in, 0)
	in.GroupBy = "source_type"
	in.Filters = analyticsFilters{TestIDs: []string{p.testID}, PositionIDs: []string{next}, StaffSources: []string{"current"},
		Open: analyticsPtr(true), Unfinished: analyticsPtr(true), HasDue: analyticsPtr(false), Issuance: []string{"unknown"}}
	c.page(t, in, 1)
	in.Filters.Missing = []string{"position_id"}
	c.page(t, in, 2)
	in.Filters.PositionIDs = nil
	c.page(t, in, 1)
	in.Filters = analyticsFilters{TestIDs: []string{p.testID}, Started: analyticsPtr(false)}
	in.Period.From, in.Period.To = p.now, p.now.Add(time.Microsecond)
	c.page(t, in, 2)
	in.Period.From, in.Period.To = p.now.Add(-time.Second), p.now
	c.page(t, in, 0)
}

func testAnalyticsPages(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	v := f.publish(t, analyticsSingle(t), 1)
	for _, choice := range []string{rightChoice, wrongChoice, rightChoice} {
		startResultPlayer(t, f, v, f.now).send(t, finishStep(choice))
	}
	diagnostic := analyticsDiagnostic(t)
	diagnostic.Test.Data.GradingScale = testGradingScale{Boundaries: []testGradeBoundary{}}
	startResultPlayer(t, f, f.publish(t, diagnostic, 2), f.now).send(t, finishStep(rightChoice))
	in := analyticsReportRequest(analyticsResults)
	in.Period.Basis = "event"
	in.Filters.TestIDs = []string{f.testID}
	in.Sort, in.Limit = &analyticsSort{"results", "desc"}, 1
	for i, want := range []string{"passed", "diagnostic", "failed", ""} {
		in.Offset = i
		page := c.page(t, in, 4)
		if page.Total != 3 || want == "" && len(page.Items) != 0 ||
			want != "" && (len(page.Items) != 1 || page.Items[0].Selection.Value != want) {
			t.Fatalf("страница %d: %+v", i, page)
		}
	}
	in.Offset, in.Sort.Direction = 0, "asc"
	if page := c.page(t, in, 4); page.Items[0].Selection.Value != "diagnostic" {
		t.Fatal(page)
	}
	in.Sort.Field, in.Sort.Direction = "outcome", "desc"
	if page := c.page(t, in, 4); page.Items[0].Selection.Value != "passed" {
		t.Fatal(page)
	}
	in.Sort, in.GroupBy = nil, "grade"
	in.Filters.Grades = []string{"исключено' OR true --"}
	c.page(t, in, 0)
	in.Filters.Missing = []string{"grade"}
	c.page(t, in, 1)
	in.Filters.Grades = []string{"Зачёт"}
	in.Limit = 2
	for _, direction := range []string{"asc", "desc"} {
		in.Sort = &analyticsSort{"grade", direction}
		page := c.page(t, in, 3)
		if page.Total != 2 || len(page.Items) != 2 || page.Items[0].Selection.Value != "Зачёт" ||
			!page.Items[1].Selection.Missing || page.Items[1].Label != "Нет данных" {
			t.Fatalf("порядок оценок %s: %+v", direction, page)
		}
	}
}

func testAnalyticsRelatedAttempts(t *testing.T, db portalPlayDB, c analyticsClient) {
	p, _ := completedResult(t, db)
	in := analyticsReportRequest(analyticsResults)
	in.Filters = analyticsFilters{
		TestIDs: []string{p.testID}, Outcomes: []string{"passed"}, Percent: &analyticsRange{Min: analyticsPtr(testNumber("100"))},
		Score: &analyticsRange{Min: analyticsPtr(testNumber("0.0001"))}, DurationSeconds: &analyticsRange{Min: analyticsPtr(testNumber("0"))},
		AttemptCount: &analyticsRange{Min: analyticsPtr(testNumber("2")), Max: analyticsPtr(testNumber("2"))},
		HasRetry:     analyticsPtr(true), Legacy: analyticsPtr(false), ResultPolicies: []string{"best"}, FinishReasons: []string{"submitted"},
	}
	c.page(t, in, 1)
	in.Filters.Correctness = []string{"incorrect"}
	c.page(t, in, 0)
	in.AttemptScope = "all_completed"
	c.page(t, in, 1)
	in.Filters.AttemptNumber = &analyticsRange{Max: analyticsPtr(testNumber("1"))}
	c.page(t, in, 0)
	in.Filters.AttemptNumber = &analyticsRange{Min: analyticsPtr(testNumber("2"))}
	in.Filters.Credited = analyticsPtr(false)
	c.page(t, in, 1)
	in.Filters.Credited = analyticsPtr(true)
	c.page(t, in, 0)
	in.Filters.Credited, in.Filters.Correctness, in.Filters.AttemptNumber = nil, nil, nil
	c.page(t, in, 1)
	in.Filters.Score.Max = analyticsPtr(testNumber("0.0001"))
	c.page(t, in, 0)
}

func testAnalyticsRelatedQuestions(t *testing.T, db portalPlayDB, c analyticsClient) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	item := s.Sections[0].Items[0]
	p := db.assign(t, s, assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, moveStep(2, rightChoice))
	p.send(t, moveStep(1, "null"))
	p.send(t, finishStep("null"))

	in := analyticsReportRequest(analyticsResults)
	in.Filters = analyticsFilters{
		TestIDs: []string{p.testID}, TestVersionIDs: []string{p.version.TestVersionID},
		QuestionIDs: []string{item.QuestionID}, QuestionRevision: item.QuestionRevision,
		QuestionTypes: []string{string(item.Question.Type)}, SectionIDs: []string{s.Sections[0].ID}, ItemIDs: []string{item.ID},
		Skipped: analyticsPtr(true), Cleared: analyticsPtr(true), TimeExpired: analyticsPtr(false), NotOpened: analyticsPtr(false),
	}
	c.page(t, in, 1)
	in.Filters.Cleared = analyticsPtr(false)
	c.page(t, in, 0)
	in.Filters.Cleared, in.Filters.NotOpened = nil, analyticsPtr(true)
	c.page(t, in, 0)
	in.Filters.QuestionRevision++
	in.Filters.NotOpened = nil
	c.page(t, in, 0)
	in.Filters.QuestionRevision--
	in.Filters.Correctness = []string{"ungraded"}
	c.page(t, in, 0)
	in.Filters = analyticsFilters{TestIDs: []string{p.testID}, Skipped: analyticsPtr(true)}
	c.page(t, in, 1)
	in.Filters.NotOpened = analyticsPtr(true)
	c.page(t, in, 1)

	// У второго сотрудника первый ответ верный. Другие вопросы в той же
	// попытке пропущены и не должны удовлетворить фильтр правильности.
	other := analyticsPeer(t, p.portalReadFixture, 2)
	second := startResultPlayer(t, other, testPublication{ID: p.version.TestVersionID}, p.now)
	second.send(t, finishStep(rightChoice))
	in.Filters = analyticsFilters{TestIDs: []string{p.testID}, Correctness: []string{"correct"},
		QuestionIDs: []string{item.QuestionID}, QuestionRevision: item.QuestionRevision}
	c.page(t, in, 1)
	in.Filters.QuestionIDs, in.Filters.QuestionRevision = []string{s.Sections[0].Items[1].QuestionID}, 0
	c.page(t, in, 0)

	for _, tc := range []struct {
		filters analyticsFilters
		field   string
	}{
		{analyticsFilters{TestIDs: []string{answerID1}, TestVersionIDs: []string{p.version.TestVersionID}}, "filters.test_version_ids"},
		{analyticsFilters{TestVersionIDs: []string{p.version.TestVersionID}, SectionIDs: []string{s.Sections[0].ID, answerID1}}, "filters.section_ids"},
		{analyticsFilters{TestIDs: []string{p.testID}, SectionIDs: []string{s.Sections[0].ID}, ItemIDs: []string{answerID1}}, "filters.item_ids"},
	} {
		in.Filters = tc.filters
		w := c.request(db.ctx, "POST", analyticsReportPath, builderJSON(t, in))
		checkQuestionHTTPError(t, w, 400, analyticsValidationFailed, tc.field)
	}
}

func TestAnalyticsSQLParameters(t *testing.T) {
	in := analyticsReportRequest(analyticsResults)
	in.GroupBy, in.Limit, in.Offset = "grade", 13, 97
	in.Sort = &analyticsSort{"results", "desc"}
	const grade = "Оценка' OR true --"
	in.Filters = analyticsFilters{Grades: []string{grade}, OrgIDs: []string{answerID1},
		Score: &analyticsRange{Max: analyticsPtr(testNumber("99999999999999.9999"))}}
	sql, args, err := resultReportSQL(in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{grade, answerID1, "99999999999999.9999", "LIMIT 13", "OFFSET 97", "statement_timestamp()"} {
		if strings.Contains(sql, raw) {
			t.Fatalf("в SQL попало %q: %s", raw, sql)
		}
	}
	if args["limit"] != in.Limit || args["offset"] != in.Offset || !strings.Contains(sql, "DESC NULLS LAST") {
		t.Fatal(sql, args)
	}
	for _, sort := range []analyticsSort{{"results", "desc; SELECT 1"}, {"p.grade", "asc"}} {
		in.Sort = &sort
		if _, _, err := resultReportSQL(in, time.Now()); err == nil {
			t.Fatalf("применена сортировка %+v", sort)
		}
	}
}
