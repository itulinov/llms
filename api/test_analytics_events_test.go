package main

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsEventReport(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		in := analyticsReportRequest(analyticsEvents)
		for _, group := range []string{"question", "placement", "event_type"} {
			in.GroupBy = group
			page := c.page(t, in, 0)
			if page.Total != 0 || len(page.Items) != 0 || len(page.Totals) != 12 {
				t.Fatal("ожидались только итоги пустой выборки", page)
			}
			checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
				"cleared": 0, "legacy": 0, "with_submissions": 0, "with_repeats": 0, "first_correct": 0, "corrected": 0,
			})
			checkResultValues(t, page.Totals, 0, "count", map[analyticsMetricID]string{"average_submissions": "", "submissions_per_issue": ""})
			for _, id := range []analyticsMetricID{"first_correct_rate", "corrected_rate", "repeat_rate"} {
				checkAnalyticsRate(t, page.Totals, id, 0, 0, "")
			}
		}
	})
	t.Run("ClearAndReplay", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, s, 1)
		p := startResultPlayer(t, f, v, f.now)
		item := s.Sections[0].Items[0]
		path := eventPath(p.id, p.out.AttemptID, item.ID)
		step := moveStep(2, wrongChoice)
		key, body := p.command(t, step)
		first := p.accept(t, step, key, p.post(body))
		p.send(t, moveStep(1, "null"))
		p.send(t, moveStep(2, rightChoice))
		p.send(t, moveStep(1, "null"))
		p.send(t, finishStep("null"))
		before := publishedHistory(t, ctx, pool, v)
		if replay := p.response(t, p.post(body)); !replay.Replayed || replay.AcceptedRevision != first.Revision {
			t.Fatal("не подтверждена повторная отправка команды")
		}
		events := admin.events(t, path, 3, 3)
		for i, kind := range []string{"submitted", "submitted", "cleared"} {
			e := events[i]
			if e.EventType != kind || e.AttemptNumber != nil || e.SequenceNumber != int64(i+1) ||
				!sameAttemptTime(e.AnsweredAt, &first.ServerTime) {
				t.Fatalf("нарушен порядок событий при лимите 1: %+v", e)
			}
		}
		in := analyticsGrouped(analyticsEvents, f.testID)
		in.Sort = &analyticsSort{"first_correct_rate", "desc"}
		page := c.page(t, in, 2)
		if page.Total != 3 || page.GroupBy != "question" || page.AttemptScope != "credited" ||
			page.Items[0].Selection.QuestionID != item.QuestionID || page.Items[0].Selection.QuestionRevision != item.QuestionRevision {
			t.Fatal("потеряны неотвеченные вопросы или перепутана редакция")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"with_submissions": 1, "with_repeats": 1, "cleared": 1, "legacy": 0, "first_correct": 0, "corrected": 0,
		})
		checkResultValues(t, page.Totals, 3, "count", map[analyticsMetricID]string{"submissions_per_issue": "0.66666666666666666667"})
		checkResultValues(t, page.Items[0].Metrics, 1, "count", map[analyticsMetricID]string{"submissions_per_issue": "2"})
		checkResultValues(t, page.Items[1].Metrics, 1, "count", map[analyticsMetricID]string{"submissions_per_issue": "0"})
		checkAnalyticsRate(t, page.Totals, "first_correct_rate", 0, 1, "0")
		checkAnalyticsRate(t, page.Totals, "corrected_rate", 0, 1, "0")
		checkAnalyticsRate(t, page.Totals, "repeat_rate", 1, 1, "100")
		in.Limit, in.Offset = 1, 2
		last := c.page(t, in, 2)
		if last.Total != 3 || !reflect.DeepEqual(last.Items, page.Items[2:]) || !reflect.DeepEqual(last.Totals, page.Totals) {
			t.Fatal("страница изменила порядок или итог")
		}
		in.Limit, in.Offset, in.GroupBy = 0, 0, "event_type"
		byType := c.page(t, in, 2)
		if byType.Total != 2 || byType.Items[0].Selection.Value != "submitted" || byType.Items[1].Selection.Value != "cleared" ||
			!reflect.DeepEqual(byType.Totals, page.Totals) {
			t.Fatal("при группировке событий изменилась кратность выдач")
		}
		checkAnalyticsCounts(t, byType.Items[0].Metrics, map[analyticsMetricID]int{"submitted": 2, "cleared": 0, "with_repeats": 1})
		checkAnalyticsCounts(t, byType.Items[1].Metrics, map[analyticsMetricID]int{"submitted": 0, "cleared": 1, "with_repeats": 0})
		in.Filters.EventTypes = []string{"submitted", "cleared", "legacy"}
		allEvents := c.page(t, in, 2)
		checkResultValues(t, allEvents.Totals, 1, "count", map[analyticsMetricID]string{"submissions_per_issue": "2"})
		if !reflect.DeepEqual(allEvents.Items, byType.Items) {
			t.Fatal("выбор всех типов изменил группы событий")
		}
		in.Filters.EventTypes = []string{"cleared"}
		only := c.page(t, in, 0)
		if only.Total != 1 || !reflect.DeepEqual(only.Items[0], byType.Items[1]) {
			t.Fatal("отбор по событию изменил историю очисток")
		}
		in.Filters.EventTypes, in.GroupBy = []string{"submitted"}, "placement"
		in.Filters.Cleared = analyticsPtr(true)
		only = c.page(t, in, 2)
		g := only.Items[0]
		if only.Total != 1 || g.Selection.ItemID != item.ID || g.Selection.TestVersionID != v.ID ||
			g.Selection.SectionID != s.Sections[0].ID || g.Selection.MaxScore == nil ||
			g.QuestionID != item.QuestionID || g.Label != item.Question.Title || g.Version != 1 || g.Incomplete {
			t.Fatal("потеряна связь с размещением", g)
		}
		checkAnalyticsCounts(t, only.Totals, map[analyticsMetricID]int{"cleared": 0, "corrected": 0})
		checkAnalyticsRate(t, only.Totals, "corrected_rate", 0, 1, "0")
		if before != publishedHistory(t, ctx, pool, v) {
			t.Fatal("чтение или повтор команды изменили историю")
		}

		// Тот же вопрос без последней очистки, верный сразу и неверный без повтора.
		q := startResultPlayer(t, f, v, f.now)
		q.send(t, moveStep(2, wrongChoice))
		q.send(t, moveStep(1, "null"))
		q.send(t, finishStep(rightChoice))
		for _, answer := range []string{rightChoice, wrongChoice} {
			startResultPlayer(t, f, v, f.now).send(t, finishStep(answer))
		}
		in = analyticsGrouped(analyticsEvents, f.testID)
		in.Filters.QuestionIDs, in.Filters.QuestionRevision = []string{item.QuestionID}, item.QuestionRevision
		in.Filters.QuestionTypes = []string{string(item.Question.Type)}
		page = c.page(t, in, 6)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"with_submissions": 4, "with_repeats": 2, "cleared": 1, "first_correct": 1, "corrected": 1,
		})
		checkResultValues(t, page.Totals, 4, "count", map[analyticsMetricID]string{"average_submissions": "1.5", "submissions_per_issue": "1.5"})
		checkAnalyticsRate(t, page.Totals, "first_correct_rate", 1, 4, "25")
		checkAnalyticsRate(t, page.Totals, "corrected_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "repeat_rate", 2, 4, "50")
		in.Filters.Correctness = []string{"correct"}
		correct := c.page(t, in, 3)
		checkHiddenRate(t, correct, "corrected_rate")
		checkAnalyticsCounts(t, correct.Totals, map[analyticsMetricID]int{"first_correct": 1, "corrected": 1})
	})
	t.Run("Attempts", func(t *testing.T) {
		s := variantSnapshotV3(t, true)
		s.Sections = s.Sections[:1]
		s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
		p := db.assign(t, s, assignmentPeriod{})
		start := p.send(t, attemptCommand{action: startAttempt})
		p.send(t, answerStep(wrongChoice))
		p.send(t, answerStep(rightChoice))
		p.send(t, finishStep("null"))
		in := analyticsGrouped(analyticsEvents, p.testID)
		in.Filters.ItemIDs = []string{start.State.Question.ItemID}
		c.page(t, in, 0)
		p.now = p.now.Add(time.Minute)
		p.connect(pool, rotateVariant)
		p.send(t, attemptCommand{action: nextAttempt})
		p.send(t, moveStep(2, "null"))
		p.send(t, answerStep(wrongChoice))
		p.send(t, finishStep("null"))
		in.Period = &analyticsPeriod{"event", p.now, p.now.Add(time.Microsecond)}
		credited := c.page(t, in, 2)
		checkAnalyticsRate(t, credited.Totals, "corrected_rate", 1, 1, "100")
		in.AttemptScope = "all_completed"
		page := c.page(t, in, 3)
		if page.Total != 1 || findAnalyticsMetric(t, page.Totals, "submitted").Basis != "finished_at" {
			t.Fatal("для событий выбран неверный период")
		}
		checkAnalyticsRate(t, page.Totals, "repeat_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "first_correct_rate", 0, 2, "0")
		in.Filters.Credited = analyticsPtr(false)
		checkAnalyticsRate(t, c.page(t, in, 1).Totals, "corrected_rate", 0, 0, "")
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		in.Filters.Credited = nil
		if !slices.Contains(c.page(t, in, 0).Excluded, analyticsExclusion{"invalidated", 2}) {
			t.Fatal("должны быть исключены две выдачи")
		}
		in.Filters.Validity = "invalidated"
		c.page(t, in, 3)
	})
}

// В схеме 012 один ответ активной попытки уже сохранён. Разрешаем
// возвращаться к нему после переноса и дважды меняем этот ответ.
func testAnalyticsLegacyEvents(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	migrateLegacyResults(t, ctx, pool, prepareAttemptUpgradeFixture(t, ctx, pool, ""))
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	in := analyticsReportRequest(analyticsEvents)
	in.Filters.Legacy = analyticsPtr(true)
	page := c.page(t, in, 0)
	if page.Total != 3 || !slices.Contains(page.Excluded, analyticsExclusion{"legacy_incomplete_history", 6}) ||
		!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 3}) || len(page.Warnings) == 0 {
		t.Fatal("не выделены закрытые до 013 попытки", page.Excluded)
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"legacy": 3, "first_correct": 0, "with_submissions": 0})
	checkAnalyticsRate(t, page.Totals, "first_correct_rate", 0, 0, "")
	checkResultValues(t, page.Totals, 0, "count", map[analyticsMetricID]string{"submissions_per_issue": ""})

	var p answerSession
	var now time.Time
	err := pool.QueryRow(ctx, `SELECT id::text,collaborator_id::text,last_activity_at FROM test_assignments
		WHERE assignment_key='active'`).Scan(&p.id, &p.owner, &now)
	if err != nil {
		t.Fatal(err)
	}
	store := pgAttemptStore{pool: pool, now: func() time.Time { return now }}
	p.out, err = store.state(ctx, p.owner, p.id)
	if err != nil {
		t.Fatal(err)
	}
	submit := func(position, option int) {
		t.Helper()
		answer := "null"
		if option >= 0 {
			answer = `{"option_id":"` + p.out.state.Question.Options[option].ID + `"}`
		}
		step := moveStep(position, answer)
		if position == 0 {
			step = finishStep(answer)
		}
		now = now.Add(time.Second)
		p.out, err = store.transact(ctx, p.owner, p.request(step))
		if err != nil {
			t.Fatal(err)
		}
	}
	submit(1, -1)
	item := p.out.state.Question.ItemID
	path := eventPath(p.id, p.out.attemptID, item)
	submit(2, 0)
	submit(1, -1)
	submit(2, 1)
	submit(3, 1)
	submit(0, 0)
	events := admin.events(t, path, 3, 3)
	if events[0].EventType != "legacy" || events[1].EventType != "submitted" || *events[1].IsCorrect ||
		events[2].EventType != "submitted" || !*events[2].IsCorrect {
		t.Fatal("ожидались две отправки после перенесённого ответа")
	}

	page = c.page(t, in, 4)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
		"legacy": 4, "with_submissions": 3, "with_repeats": 1, "first_correct": 2, "corrected": 0,
	})
	checkAnalyticsRate(t, page.Totals, "repeat_rate", 1, 3, "33.3333333333333333")
	checkAnalyticsRate(t, page.Totals, "first_correct_rate", 2, 2, "100")
	checkAnalyticsRate(t, page.Totals, "corrected_rate", 0, 0, "")
	checkResultValues(t, page.Totals, 2, "count", map[analyticsMetricID]string{"submissions_per_issue": "1"})
	checkResultValues(t, page.Totals, 3, "count", map[analyticsMetricID]string{"average_submissions": "1.3333333333333333"})
	if findAnalyticsMetric(t, page.Totals, "submissions_per_issue").Excluded != 7 {
		t.Fatal("перенесённые события исказили среднее на выдачу")
	}

	in.Filters.EventTypes, in.Filters.ItemIDs = []string{"submitted"}, []string{item}
	page = c.page(t, in, 2)
	if page.Total != 1 || !page.Items[0].Incomplete || !slices.Contains(page.Excluded, analyticsExclusion{"legacy_incomplete_history", 1}) {
		t.Fatal("отбор по типу события скрыл неполноту истории", page.Excluded)
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"legacy": 0, "corrected": 0})
	checkAnalyticsRate(t, page.Totals, "first_correct_rate", 0, 0, "")
	checkAnalyticsRate(t, page.Totals, "corrected_rate", 0, 0, "")
	in.GroupBy, in.Filters.EventTypes = "event_type", []string{"legacy"}
	page = c.page(t, in, 0)
	if page.Total != 1 || page.Items[0].Selection.Value != "legacy" || !page.Items[0].Incomplete {
		t.Fatal("нет группы перенесённых событий")
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"legacy": 3})
}
