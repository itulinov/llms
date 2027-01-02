package main

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (c analyticsClient) details(t *testing.T, in analyticsRequest, metric analyticsMetricID, part string) analyticsResponse[analyticsRecord] {
	t.Helper()
	in.Metric, in.DetailPart = metric, part
	w := c.request(c.ctx, "POST", analyticsDetailsPath, builderJSON(t, in))
	if w.Code != 200 {
		t.Fatalf("детализация %s: %d %s", builderJSON(t, in), w.Code, w.Body)
	}
	out := questionResult[analyticsResponse[analyticsRecord]](t, w, 200)
	checkBuilderJSON(t, out, w.Body.String())
	if out.ServerTime.IsZero() || out.Metric == nil || out.Metric.ID != metric || out.Items == nil || out.Warnings == nil || out.Excluded == nil {
		t.Fatalf("неполная детализация %s", w.Body)
	}
	return out
}

// Проверяем все объявленные части показателей, в том числе пустые выборки.
// У взвешенного процента считаются наблюдения, а не единицы баллов.
func (c analyticsClient) checkDetails(t *testing.T, in analyticsRequest, metrics []analyticsMetric) {
	t.Helper()
	for _, m := range metrics {
		for _, part := range m.DetailParts {
			out := c.details(t, in, m.ID, part)
			n := m.SampleSize
			if part == "numerator" && m.ID != "weighted_percent" {
				var err error
				n, err = strconv.ParseInt(string(*m.Numerator), 10, 64)
				if err != nil {
					t.Fatal(err)
				}
			}
			if out.Total != n || int64(len(out.Items)) != min(n, 50) ||
				!reflect.DeepEqual(out.Metric.Value, m.Value) || out.Metric.SampleSize != m.SampleSize ||
				!reflect.DeepEqual(out.Metric.Numerator, m.Numerator) || !reflect.DeepEqual(out.Metric.Denominator, m.Denominator) {
				t.Fatalf("%s %s %s ожидалось %d строк, показатель %s, получено %s", in.Report, m.ID, part, n, builderJSON(t, m), builderJSON(t, out))
			}
		}
	}
}

func testAnalyticsDetails(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	id := testAnalyticsLifecycle(t, db, admin)
	for _, report := range []analyticsReport{analyticsAssignments, analyticsResults, analyticsAttempts, analyticsSections, analyticsQuestions, analyticsEvents, analyticsTests} {
		t.Run(string(report), func(t *testing.T) {
			in := analyticsGrouped(report, id)
			page := questionResult[analyticsResponse[analyticsGroup]](t, c.request(ctx, "POST", analyticsReportPath, builderJSON(t, in)), 200)
			c.checkDetails(t, in, page.Totals)
			in.Selection = &page.Items[0].Selection
			c.checkDetails(t, in, page.Items[0].Metrics)
		})
	}
	t.Run("Histogram", func(t *testing.T) {
		in := resultReportRequest(id)
		in.GroupBy = "percent_bin"
		in.Filters.PercentBounds = []testNumber{"50", "100"}
		page := c.page(t, in, 3)
		in.Selection = &page.Items[0].Selection
		c.checkDetails(t, in, page.Items[0].Metrics)
		selected := in.Selection
		in.Selection = nil
		den := c.details(t, in, "percent_rate", "denominator")
		if den.Total != 3 || *den.Metric.Denominator != "3" || den.Metric.Value != nil {
			t.Fatal(den)
		}
		in.Selection = selected
		in.Sort = &analyticsSort{"value", "desc"}
		in.Limit, in.Offset = 1, 1
		part := c.details(t, in, "percent_rate", "denominator")
		if part.Total != 3 || len(part.Items) != 1 {
			t.Fatal(part)
		}
		in.Offset = 3
		if page := c.details(t, in, "percent_rate", "denominator"); page.Total != 3 || len(page.Items) != 0 {
			t.Fatal(page)
		}
	})
}

func testAnalyticsLegacyDetails(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	testAnalyticsLegacy(t, ctx, pool)
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	in := analyticsReportRequest(analyticsQuestions)
	in.Filters.MinSample = 2
	page := c.page(t, in, 5)
	in.Selection = &page.Items[0].Selection
	c.checkDetails(t, in, page.Items[0].Metrics)
}

func testAnalyticsDetailDistribution(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	s := storedSnapshot(t, 1)
	p := db.assign(t, s, assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, moveStep(2, rightChoice))
	p.send(t, moveStep(3, answerIDs("option_ids", answerID1)))
	p.send(t, sectionStep(`{"text":"Закрытый ответ"}`))
	p.send(t, moveStep(2, `{"value":0.000001}`))
	q := p.out.State.Question
	p.send(t, moveStep(3, string(builderJSON(t, testAnswer{Pairs: []testAnswerPair{
		{q.Left[0].ID, q.Right[1].ID}, {q.Left[1].ID, q.Right[0].ID},
	}}))))
	p.send(t, finishStep(answerIDs("ordered_ids", answerID2, answerID1)))
	t.Run("QuestionScore", func(t *testing.T) {
		// У всех шести ответов одна попытка. Её балл не задаёт порядок вопросов.
		in := analyticsGrouped(analyticsQuestions, p.testID)
		in.Limit = 1
		for _, direction := range []string{"asc", "desc"} {
			in.Sort = &analyticsSort{"score", direction}
			page := c.details(t, in, "average_score", "records")
			if page.Total != 6 || len(page.Items) != 1 || page.Items[0].Value == nil ||
				(*page.Items[0].Value == "0") != (direction == "asc") {
				t.Fatalf("сортировка ответов по баллу %s: %s", direction, builderJSON(t, page.Items))
			}
		}
	})
	for _, section := range s.Sections {
		for _, item := range section.Items {
			t.Run(string(item.Question.Type), func(t *testing.T) {
				in := distributionRequest(p.testID, item)
				page := c.page(t, in, 1)
				c.checkDetails(t, in, page.Totals)
				if item.Question.Type == questionNumerical {
					in.Filters.QuestionTypes = []string{string(questionNumerical)}
					in.Filters.NumericBounds = []questionDecimal{-1, 1}
					page = c.page(t, in, 1)
				}
				for _, group := range page.Items {
					in.Selection = &group.Selection
					c.checkDetails(t, in, group.Metrics)
				}
				if item.Question.Type == questionMultipleChoice {
					in.Selection = &analyticsSelection{ID: answerID3}
					in.Metric, in.DetailPart = "choices", "records"
					checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsDetailsPath, builderJSON(t, in)), 404, "test_analytics_not_found", "selection")
				}
			})
		}
	}
}

func testAnalyticsDetailPeriods(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Values", func(t *testing.T) { testAnalyticsPeriodValues(t, c, pool) })
	f := newPortalReader(t, ctx, pool)
	start := f.now.Truncate(24 * time.Hour).Add(-48 * time.Hour)
	v := f.publish(t, analyticsSingle(t), 1)
	prior := startResultPlayer(t, f, v, start.Add(-time.Hour))
	prior.send(t, finishStep(rightChoice))
	for _, choice := range []string{rightChoice, wrongChoice} {
		startResultPlayer(t, f, v, start.Add(time.Hour)).send(t, finishStep(choice))
	}
	next := f.publish(t, analyticsSingle(t), 2)
	last := startResultPlayer(t, f, next, start.Add(25*time.Hour))
	last.send(t, finishStep(rightChoice))
	in := analyticsGrouped(analyticsSummary, f.testID)
	in.Period.From, in.Period.To = start, start.Add(48*time.Hour)
	in.Interval = "day"
	page := c.calendar(t, in)
	c.checkDetails(t, in, page.Totals)
	for _, series := range page.Series {
		t.Run(series.GroupBy+"-"+string(series.Metric), func(t *testing.T) {
			req := in
			req.GroupBy = series.GroupBy
			for _, g := range series.Points {
				req.Selection = &g.Selection
				c.checkDetails(t, req, g.Metrics)
			}
		})
	}
	in.Report, in.Metric = analyticsDynamics, "assigned"
	page = c.calendar(t, in)
	in.ComparisonSide = "previous"
	for i, want := range []int64{1, 2} {
		in.Selection = &page.Items[i].Selection
		d := c.details(t, in, "assigned", "records")
		if d.Total != want || d.PreviousPeriod == nil || d.Metric.Comparison == nil || *d.Metric.Comparison.Previous != *analyticsInteger(want) || i == 0 && d.Items[0].AssignmentID != prior.id {
			t.Fatal(d)
		}
	}
	releases := analyticsGrouped(analyticsPublications, f.testID)
	releases.Selection = &analyticsSelection{ID: next.ID}
	for _, id := range publicationChanges {
		releases.ComparisonSide = "current"
		d := c.details(t, releases, id, "records")
		if d.Total != 1 || d.Items[0].TestVersionID != next.ID {
			t.Fatal(d)
		}
		releases.ComparisonSide = "previous"
		old := c.details(t, releases, id, "records")
		if old.Total != 3 || old.Items[0].TestVersionID != v.ID || !reflect.DeepEqual(old.Metric.Value, d.Metric.Value) {
			t.Fatal(old)
		}
	}
	in = analyticsGrouped(analyticsTests, f.testID)
	d := c.details(t, in, "results_per_participant", "records")
	if d.Total != 1 || *d.Items[0].Value != "4" || *d.Metric.Sum != "4" {
		t.Fatal(d)
	}
	in = analyticsGrouped(analyticsResults, f.testID)
	in.Limit, in.Sort = 1, &analyticsSort{"value", "asc"}
	d = c.details(t, in, "average_percent", "records")
	if d.Total != 4 || *d.Items[0].Value != "0" || *d.Metric.Sum != "300" {
		t.Fatal(d)
	}
	checkAssignmentChange(t, admin.invalidate(t, last.id, last.id, last.out.Revision, "Проверка актуальности"), last.id, last.out.Revision+1)
	after := c.details(t, in, "average_percent", "records")
	if after.Total != 3 || *after.Metric.Sum != "200" || !after.ServerTime.After(d.ServerTime) {
		t.Fatal(after)
	}
}

func testAnalyticsDetailNavigation(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Attempts", func(t *testing.T) {
		s := analyticsSingle(t)
		s.Test.Data.Attempts = &testAttempts{Limit: 51, ResultPolicy: "best"}
		p := db.assign(t, s, assignmentPeriod{})
		for i := 0; i < 51; i++ {
			action := nextAttempt
			if i == 0 {
				action = startAttempt
			}
			p.send(t, attemptCommand{action: action})
			p.send(t, finishStep(wrongChoice))
		}
		in := analyticsGrouped(analyticsAttempts, p.testID)
		in.Selection = &analyticsSelection{Number: 51}
		d := c.details(t, in, "launches", "records")
		a := d.Items[0]
		if d.Total != 1 || a.AttemptOffset == nil || *a.AttemptOffset != 50 || a.AttemptNumber != 51 || a.ResultID != p.id ||
			admin.attempts(t, p.id, "?offset=50", 51, 1)[0].ID != a.AttemptID {
			t.Fatal(d)
		}
		in.ComparisonSide = "previous"
		first := c.details(t, in, "average_change", "records")
		if first.Total != 1 || first.Items[0].AttemptNumber != 1 || *first.Metric.Sum != "0" {
			t.Fatal(first)
		}
		in.ComparisonSide = "current"
		if final := c.details(t, in, "average_change", "records"); final.Items[0].AttemptNumber != 51 {
			t.Fatal(final)
		}
		in.ComparisonSide = ""
		in.Selection = nil
		in.Offset, in.Sort = 50, &analyticsSort{"attempt_number", "asc"}
		if last := c.details(t, in, "launches", "records"); last.Total != 51 || !reflect.DeepEqual(last.Items, d.Items) {
			t.Fatal(last)
		}
	})
	t.Run("Questions", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		first := &s.Sections[0]
		for i := 4; i <= 50; i++ {
			item := first.Items[1]
			item.ID = creationID("item", t.Name(), strconv.Itoa(i)).String()
			item.QuestionID = creationID("question", t.Name(), strconv.Itoa(i)).String()
			item.Question.ID, item.SortOrder = item.QuestionID, i*10
			first.Items = append(first.Items, item)
		}
		p := db.assign(t, s, assignmentPeriod{})
		start := p.send(t, attemptCommand{action: startAttempt})
		p.send(t, sectionStep("null"))
		p.send(t, finishStep(`{"value":1}`))
		in := analyticsGrouped(analyticsQuestions, p.testID)
		in.Filters.ItemIDs = []string{s.Sections[1].Items[0].ID}
		a := c.details(t, in, "issued", "records").Items[0]
		if a.AttemptID != start.AttemptID || a.Position != 51 || a.SectionPosition != 1 || *a.QuestionOffset != 50 || *a.SectionOffset != 0 ||
			admin.questions(t, p.id, a.AttemptID, "?offset=50", 53, 3)[0].ItemID != a.ItemID {
			t.Fatal(a)
		}
		in.Filters.SectionIDs = []string{a.SectionID}
		b := c.details(t, in, "issued", "records").Items[0]
		if *b.QuestionOffset != 0 || b.ProtocolSectionID != a.SectionID ||
			admin.questions(t, p.id, a.AttemptID, "?section_id="+b.ProtocolSectionID, 3, 3)[0].ItemID != a.ItemID {
			t.Fatal(b)
		}
		in.GroupBy = "placement"
		in.Selection = &c.page(t, in, 1).Items[0].Selection
		if d := c.details(t, in, "issued", "records"); d.Total != 1 || d.Items[0].ItemID != b.ItemID {
			t.Fatal(d)
		}
		in.Filters = analyticsFilters{TestIDs: []string{p.testID}}
		in.Selection = &analyticsSelection{TestVersionID: a.TestVersionID, SectionID: first.ID, ItemID: a.ItemID, MaxScore: analyticsPtr(testNumber("2.5"))}
		in.Metric, in.DetailPart = "issued", "records"
		checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsDetailsPath, builderJSON(t, in)), 404, "test_analytics_not_found", "selection")
	})
	t.Run("Events", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := db.assign(t, s, assignmentPeriod{})
		start := p.send(t, attemptCommand{action: startAttempt})
		for i := 0; i < 25; i++ {
			p.send(t, moveStep(2, wrongChoice))
			p.send(t, moveStep(1, "null"))
			p.send(t, moveStep(2, "null"))
			p.send(t, moveStep(1, "null"))
		}
		p.send(t, finishStep(rightChoice))
		in := analyticsGrouped(analyticsEvents, p.testID)
		in.Filters.EventTypes = []string{"submitted"}
		in.Sort = &analyticsSort{"sequence_number", "desc"}
		in.Limit = 1
		d := c.details(t, in, "submitted", "records")
		e := d.Items[0]
		if d.Total != 26 || e.SequenceNumber != 51 || *e.EventOffset != 50 || e.AttemptID != start.AttemptID || e.ItemID != start.State.Question.ItemID ||
			admin.events(t, eventPath(p.id, e.AttemptID, e.ItemID)+"?offset=50", 51, 1)[0].SequenceNumber != 51 {
			t.Fatal(d)
		}
		in.Filters.EventTypes, in.Sort, in.Limit = nil, nil, 0
		in.GroupBy = "event_type"
		for _, g := range c.page(t, in, 26).Items {
			in.Selection = &g.Selection
			c.checkDetails(t, in, g.Metrics)
		}
		bad := strings.Replace(string(builderJSON(t, in)), `"selection":{`, `"selection":{"attempt_id":"`+e.AttemptID+`",`, 1)
		bad = strings.Replace(bad, `"report":`, `"metric":"submitted","detail_part":"records","report":`, 1)
		checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsDetailsPath, []byte(bad)), 400, analyticsValidationFailed, "selection.attempt_id")
	})
}

func testAnalyticsSparseDetails(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	migration := prepareAttemptUpgrade(t, ctx, pool)
	f := recipientFixture{ctx: ctx, pool: pool}
	f.exec(t, `
        INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assigned_by,assignment_key)
        SELECT test_id,test_version_id,collaborator_id,'manual','manual',assigned_by,'sparse' FROM test_assignments WHERE assignment_key='current';
        UPDATE test_assignments SET status='in_progress',started_at=now() WHERE assignment_key='sparse';
        INSERT INTO test_assignment_answers(assignment_id,question_id,question_revision,section_id,item_id,position,max_score,data,score)
        SELECT a.id,b.question_id,b.question_revision,b.section_id,b.item_id,101,b.max_score,b.data,0
        FROM test_assignments a CROSS JOIN test_assignment_answers b JOIN test_assignments src ON src.id=b.assignment_id
        WHERE src.assignment_key='current' AND a.assignment_key='sparse' AND b.position=1;
        UPDATE test_assignments SET status='completed',finish_reason='timeout',finished_at=started_at+interval '5 minutes',
        score=0,max_score=5,score_percent=0,is_passed=false WHERE assignment_key='sparse'`)
	migrateLegacyResults(t, ctx, pool, migration)
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	in := analyticsReportRequest(analyticsQuestions)
	in.Sort = &analyticsSort{"position", "desc"}
	a := c.details(t, in, "issued", "records").Items[0]
	if a.Position != 101 || *a.QuestionOffset != 0 || admin.questions(t, a.AssignmentID, a.AttemptID, "", 1, 1)[0].ItemID != a.ItemID {
		t.Fatal(a)
	}
}

func TestAnalyticsClosedPoint(t *testing.T) {
	in := calendarRequest(analyticsDynamics, "event", "2024-12-31T00:00:00Z", "2025-01-02T00:00:00Z")
	in.GroupBy, in.Metric = "interval", "assigned"
	midnight := in.Period.From.Add(24 * time.Hour)
	before, err := in.calendar(midnight.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	after, err := in.calendar(midnight.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	in.Selection = &before.points[0].Selection
	series := []analyticsSeries{{GroupBy: in.GroupBy, Metric: in.Metric, Points: after.points}}
	point, key := in.selectedPoint(series)
	if point == nil || key != 1 || point.Partial || !point.Selection.To.Equal(midnight) {
		t.Fatalf("точка не найдена после полуночи: %v, %d", point, key)
	}
	in.Selection.To = after.points[1].Selection.To
	if point, _ := in.selectedPoint(series); point != nil {
		t.Fatal("граница из следующего интервала принята")
	}
}

func testAnalyticsPeriodValues(t *testing.T, c analyticsClient, pool *pgxpool.Pool) {
	f := newPortalReader(t, c.ctx, pool)
	v := f.publish(t, analyticsSingle(t), 1)
	in := calendarRequest(analyticsSummary, "event", "2024-04-01T00:00:00Z", "2024-04-02T00:00:00Z")
	in.Filters.TestIDs = []string{f.testID}
	for i, answer := range []string{wrongChoice, rightChoice} {
		p := startResultPlayer(t, f, v, in.Period.From.Add(time.Duration(i)*time.Hour))
		p.now = p.now.Add(time.Duration(2+2*i) * time.Second)
		p.send(t, finishStep(answer))
	}
	for _, tc := range []struct{ field, metric, group, min, max string }{
		{"score", "percent", "percent_bin", "0", "100"},
		{"score_percent", "percent", "percent_bin", "0", "100"},
		{"duration_seconds", "duration", "duration_bin", "2", "4"},
	} {
		for direction, expected := range map[string]string{"asc": tc.min, "desc": tc.max} {
			req := in
			req.Sort = &analyticsSort{tc.field, direction}
			for _, report := range []analyticsReport{analyticsDynamics, analyticsSummary} {
				req.Report = report
				out := c.details(t, req, analyticsMetricID("average_"+tc.metric), "records")
				if len(out.Items) != 2 || *out.Items[0].Value != testNumber(expected) {
					t.Errorf("%s %s %s: %s", report, tc.field, direction, builderJSON(t, out.Items))
				}
			}
			req.GroupBy = tc.group
			req.Selection = &analyticsSelection{Bin: analyticsPtr(0)}
			req.Metric, req.DetailPart = analyticsMetricID(tc.metric+"_rate"), "denominator"
			req.Format, req.IncludePersonalData = "csv", true
			file := readAnalyticsCSV(t, c.request(c.ctx, "POST", analyticsExportPath, builderJSON(t, req)))
			if len(file.data) != 2 || file.data[0]["value"] != expected {
				t.Errorf("CSV %s %s: %v", tc.field, direction, file.data)
			}
			req.Format, req.IncludePersonalData = "", false
			for _, part := range []string{"records", "numerator", "denominator"} {
				metric := req.Metric
				if part == "records" {
					metric = analyticsMetricID(tc.metric + "_count")
				}
				got := c.details(t, req, metric, part)
				results := req
				results.Report, results.Interval = analyticsResults, ""
				want := c.details(t, results, metric, part)
				if len(got.Items) != len(want.Items) || len(got.Items) == 0 {
					t.Fatalf("%s %s: %d записей вместо %d", metric, part, len(got.Items), len(want.Items))
				}
				for i, row := range want.Items {
					if got.Items[i].AssignmentID != row.AssignmentID || *got.Items[i].Value != *row.Value {
						t.Errorf("%s %s: разные значения сводки и отчёта для %s", metric, part, row.AssignmentID)
					}
				}
			}
		}
	}
}
