package main

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func resultClients(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (resultReader, portalPlayDB) {
	t.Helper()
	author, editor := questionAdmins(t, ctx, pool)
	author.handler = assignmentHandler(pool, pgAuthStore{pool})
	editor.handler = resultHandler(pool, pgAuthStore{pool})
	return resultReader{editor, ctx}, portalPlayDB{ctx, pool, author}
}

func (c resultReader) attempts(t *testing.T, id, query string, total int64, count int) []resultAttempt {
	t.Helper()
	path := testResultsPath + "/" + strings.ToUpper(id) + "/attempts" + query
	w := c.request(c.ctx, "GET", path, nil)
	page := questionResult[testPage[resultAttempt]](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || page.Total != total || page.Items == nil || len(page.Items) != count {
		t.Fatalf("ожидалось %d из %d попыток, получено %s", count, total, w.Body)
	}
	for i, row := range page.Items {
		if row.AssignmentID != id || i > 0 && row.AttemptNumber <= page.Items[i-1].AttemptNumber {
			t.Fatalf("нарушены состав или порядок попыток: %s", w.Body)
		}
	}
	return page.Items
}

func (c resultReader) attempt(t *testing.T, row resultAttempt) resultAttemptDetail {
	t.Helper()
	path := testResultsPath + "/" + row.AssignmentID + "/attempts/" + strings.ToUpper(row.ID)
	w := c.request(c.ctx, "GET", path, nil)
	got := questionResult[resultAttemptDetail](t, w, 200)
	checkBuilderJSON(t, got, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || !reflect.DeepEqual(got.resultAttempt, row) || got.Sections == nil {
		t.Fatalf("сводка попытки изменилась или отсутствует массив разделов: %s", w.Body)
	}
	return got
}

func testPostgresResultAttempts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	c.missing(t, answerID1+"/attempts")
	for _, tc := range []struct {
		name, policy string
		diagnostic   bool
		credit       int
	}{
		{"Best", "best", false, 1},
		{"Last", "last", false, 2},
		{"Diagnostic", "best", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := variantSnapshotV3(t, true)
			s.Sections = s.Sections[:1]
			s.Sections[0].OrderMode = "sequential"
			third := &s.Sections[0].Items[2]
			third.EffectivePoints, third.Question.DefaultPoints = "10.8765", "10.8765"
			s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: tc.policy, AllowAfterPass: true, ReselectQuestions: true}
			if tc.diagnostic {
				s.Test.Data.PassingMode, s.Test.Data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
			}
			due := attemptInstant(time.Now().Add(time.Hour))
			p := db.assign(t, s, assignmentPeriod{DueAt: &due})
			c.missing(t, p.id+"/attempts")
			first := p.send(t, attemptCommand{action: startAttempt})
			p.send(t, answerStep(wrongChoice))
			p.send(t, answerStep(rightChoice))
			wait := p.send(t, finishStep("null"))
			c.missing(t, p.id+"/attempts")
			c.missing(t, p.id+"/attempts/"+first.AttemptID)

			// Продление между запусками не должно подменить срок первой попытки.
			extended := due.Add(time.Hour)
			client := scheduleClient{db.admin, ctx}
			w := client.send(t, p.id, "extend", &assignmentExtendInput{wait.Revision, extended})
			checkAssignmentChange(t, w, p.id, wait.Revision+1)
			p.now = p.now.Add(time.Second)
			p.connect(pool, rotateVariant)
			p.read(t)
			second := p.send(t, attemptCommand{action: nextAttempt})
			p.now = p.now.Add(2*time.Second + time.Microsecond)
			p.send(t, answerStep(wrongChoice))
			p.send(t, finishStep("null"))

			before := p.history(t)
			rows := c.attempts(t, p.id, "", 2, 2)
			c.attempts(t, p.id, "?offset=2", 2, 0)
			c.missing(t, p.id+"/attempts/"+answerID1)
			card := c.card(t, p.id)
			if card.CreditedAttemptID != rows[tc.credit-1].ID || card.ResultPolicy != tc.policy ||
				rows[0].ID != first.AttemptID || rows[1].ID != second.AttemptID ||
				!rows[0].StartedAt.Equal(first.ServerTime) || !rows[0].FinishedAt.Equal(wait.ServerTime) ||
				!rows[1].StartedAt.Equal(second.ServerTime) || !rows[1].FinishedAt.Equal(p.now) ||
				!sameAttemptTime(rows[0].EffectiveDueAt, &due) || !sameAttemptTime(rows[1].EffectiveDueAt, &extended) ||
				rows[0].DurationSeconds != "0.000000" || rows[1].DurationSeconds != "2.000001" ||
				rows[0].MaxScore != "100000009.8764" || rows[1].MaxScore != "100000010.8764" ||
				rows[0].Score != "99999999.9999" || rows[1].Score != "0.0000" ||
				rows[0].Grade == nil || *rows[0].Grade != "Зачёт" || rows[1].Grade == nil || *rows[1].Grade != "Повторить" {
				t.Fatalf("потеряны сроки, выборка или зачёт попытки: %s", builderJSON(t, rows))
			}
			for i, row := range rows {
				one := c.attempts(t, p.id, []string{"?limit=1", "?limit=1&offset=1"}[i], 2, 1)
				if !reflect.DeepEqual(row, one[0]) || row.AttemptNumber != i+1 || row.Legacy ||
					row.IsCredited != (i+1 == tc.credit) || row.IssuedCount != 2 || row.FinishReason != attemptSubmitted ||
					(row.IsPassed == nil) != tc.diagnostic || row.IsPassed != nil && *row.IsPassed != (i == 0) {
					t.Fatalf("неверные сведения о попытке: %s", builderJSON(t, row))
				}
				detail := c.attempt(t, row)
				if len(detail.Sections) != 1 || detail.Sections[0].AnsweredCount != 1 ||
					detail.Sections[0].Score != row.Score || detail.Sections[0].MaxScore != row.MaxScore ||
					detail.Sections[0].ScorePercent != row.ScorePercent || detail.Sections[0].IsPassed == nil ||
					*detail.Sections[0].IsPassed != (i == 0) {
					t.Fatalf("результат раздела не соответствует выбранной попытке: %s", builderJSON(t, detail))
				}
			}
			if p.history(t) != before {
				t.Fatal("чтение изменило историю попыток")
			}
		})
	}
	t.Run("Ownership", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts.Limit = 1
		v := f.publish(t, s, 1)
		a := startResultPlayer(t, f, v, f.now)
		first := a.out.AttemptID
		a.send(t, finishStep(rightChoice))
		b := startResultPlayer(t, f, v, f.now.Add(time.Second))
		second := b.out.AttemptID
		b.send(t, finishStep(wrongChoice))
		c.missing(t, a.id+"/attempts/"+second)
		c.missing(t, b.id+"/attempts/"+first)
		c.missing(t, protocolPath(a.id, second))
		c.missing(t, protocolPath(b.id, first))
	})
}

func prepareLegacyResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	migrateLegacyResults(t, ctx, pool, prepareAttemptUpgrade(t, ctx, pool))
}

func migrateLegacyResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool, sql []byte) {
	t.Helper()
	if applied, err := migrateAttempts(ctx, pool, string(sql)); err != nil || !applied {
		t.Fatalf("переход на 013 с активной попыткой: %v", err)
	}
	for _, name := range []string{"014_manage_test_assignments", "015_test_result_invalidation"} {
		migration, err := os.ReadFile("../postgres/migrations/" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(migration)); err != nil {
			t.Fatal(err)
		}
	}
}

func testPostgresResultLegacy(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	c, _ := resultClients(t, ctx, pool)
	for _, tc := range []struct {
		key   string
		score testNumber
	}{
		{"current", "3.7500"}, {"outdated", "0.0000"}, {"invalidated", "1.2500"},
	} {
		var id string
		var due time.Time
		if err := pool.QueryRow(ctx, "SELECT id::text, due_at FROM test_assignments WHERE assignment_key=$1", tc.key).
			Scan(&id, &due); err != nil {
			t.Fatal(err)
		}
		row := c.attempts(t, id, "", 1, 1)[0]
		detail := c.attempt(t, row)
		if !row.Legacy || !row.IsCredited || !sameAttemptTime(row.EffectiveDueAt, &due) || row.Score != tc.score ||
			row.MaxScore != "5.0000" || row.IssuedCount != 3 || len(detail.Sections) != 0 {
			t.Fatalf("изменена сводка или добавлены отсутствующие итоги 012: %s", builderJSON(t, detail))
		}
		questions := c.questions(t, id, row.ID, "", 3, 3)
		first := questions[0]
		if first.Content != "Сколько будет 1 + 1?" || len(first.Options) != 2 || first.Options[0].Text != "1" ||
			first.Options[1].Text != "2" || first.Answer == nil || first.IsCorrect == nil ||
			*first.IsCorrect != (tc.key != "outdated") || first.AnsweredAt == nil ||
			(questions[2].StartedAt != nil) != (tc.key == "current") || questions[2].Answer != nil {
			t.Fatalf("изменена историческая выдача 012: %s", builderJSON(t, questions))
		}
	}

	// Перенесённая активная попытка закрывается по таймеру уже на новой схеме.
	var id, owner string
	var end time.Time
	err := pool.QueryRow(ctx, `SELECT id::text, collaborator_id::text, next_timeout_at
		FROM test_assignments WHERE assignment_key='active'`).Scan(&id, &owner, &end)
	if err != nil {
		t.Fatal(err)
	}
	store := pgAttemptStore{pool: pool, now: func() time.Time { return end }}
	if _, err := store.state(ctx, owner, id); err != nil {
		t.Fatal(err)
	}
	detail := c.attempt(t, c.attempts(t, id, "", 1, 1)[0])
	if !detail.Legacy || detail.FinishReason != attemptTimeout || len(detail.Sections) != 1 ||
		detail.Sections[0].AnsweredCount != 1 || detail.Sections[0].Score != detail.Score ||
		!sameAttemptTime(detail.Sections[0].FinishedAt, &end) {
		t.Fatalf("потеряны сохранённые после переноса итоги: %s", builderJSON(t, detail))
	}
	questions := c.questions(t, id, detail.ID, "", 3, 3)
	if questions[0].Answer == nil || questions[0].Answer.OptionID != strings.ToUpper(questions[0].Options[1].ID) ||
		questions[1].StartedAt == nil || questions[2].StartedAt != nil {
		t.Fatal("изменён ответ или время открытия вопроса при продолжении после переноса")
	}
}

func testPostgresResultSections(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	t.Run("Thresholds", func(t *testing.T) {
		s := storedSnapshot(t, 3)
		s.Test.Data.Attempts.Limit = 1
		low, high := testNumber("2.4999"), testNumber("2.5001")
		half, five := testNumber("50"), testNumber("5")
		s.Test.Data.PassingMode, s.Test.PassingPercent, s.Test.PassingPoints = "points", nil, &five
		first, second := &s.Sections[0], &s.Sections[1]
		first.Items, second.Items = first.Items[:2], second.Items[:2]
		first.PassingPercent = &half
		second.Data.SchemaVersion, second.Data.PassingMode, second.PassingPoints = 2, "points", &high
		for i, costs := range [][]testNumber{{low, high}, {high, low}} {
			for j, cost := range costs {
				item := &s.Sections[i].Items[j]
				item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
			}
		}
		p := db.assign(t, s, assignmentPeriod{})
		start := p.send(t, attemptCommand{action: startAttempt})
		p.now = p.now.Add(time.Second + time.Microsecond)
		p.send(t, answerStep(rightChoice))
		boundary := p.send(t, sectionStep("null")).ServerTime
		p.now = p.now.Add(3 * time.Second)
		p.send(t, finishStep(`{"value":-50}`))

		// Новые названия и пороги не должны заменить сведения первой публикации.
		changed := storedSnapshot(t, 3)
		changed.Sections[0].Name = "Новый раздел"
		p.publish(t, changed, 2)
		before := p.history(t)
		detail := c.attempt(t, c.attempts(t, p.id, "", 1, 1)[0])
		if !detail.RequireAllSections || detail.IsPassed == nil || *detail.IsPassed || detail.Score != "5.0000" ||
			detail.MaxScore != "10.0000" || len(detail.Sections) != 2 || detail.DurationSeconds != "4.000001" {
			t.Fatalf("не учтён обязательный порог раздела: %s", builderJSON(t, detail))
		}
		for i, part := range detail.Sections {
			if part.SectionID != s.Sections[i].ID || part.SectionNumber != i+1 || part.Name != s.Sections[i].Name ||
				part.IssuedCount != 2 || part.AnsweredCount != 1 || part.Score != []testNumber{low, high}[i] ||
				part.MaxScore != "5.0000" || part.ScorePercent != "50.00" || part.IsPassed == nil || *part.IsPassed != (i == 1) ||
				part.FinishReason == nil || *part.FinishReason != attemptSubmitted || part.DurationSeconds == nil ||
				*part.DurationSeconds != []testNumber{"1.000001", "3.000000"}[i] {
				t.Fatalf("неверные сведения о разделе: %s", builderJSON(t, part))
			}
		}
		a, b := detail.Sections[0], detail.Sections[1]
		if !sameTestNumber(a.PassingPercent, &half) || a.PassingPoints != nil || b.PassingPercent != nil ||
			!sameTestNumber(b.PassingPoints, &high) || !sameAttemptTime(a.StartedAt, &start.ServerTime) ||
			!sameAttemptTime(a.FinishedAt, &boundary) || !sameAttemptTime(b.StartedAt, &boundary) ||
			!sameAttemptTime(b.FinishedAt, &p.now) || p.history(t) != before {
			t.Fatal("изменились пороги, время разделов или история прохождения")
		}
	})
	for _, tc := range []struct {
		name   string
		limit  int
		reason attemptFinishReason
	}{
		{"TestTimeout", 10, attemptTimeout},
		{"Deadline", 10, attemptDeadline},
		{"SectionTimeout", 45, attemptTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			s.Test.Data.DeadlinePolicy = "hard"
			s.Sections[0].Items[0].Question.Data.Settings.MaxAttempts = 2
			period := assignmentPeriod{TimeLimitSeconds: &tc.limit}
			if tc.reason == attemptDeadline {
				due := attemptInstant(time.Now().Add(time.Hour))
				period.DueAt = &due
			}
			p := db.assign(t, s, period)
			if period.DueAt != nil {
				// При совпадении сроков приоритет у назначения.
				p.now = period.DueAt.Add(-10 * time.Second)
			}
			start := p.send(t, attemptCommand{action: startAttempt})
			p.send(t, answerStep(wrongChoice))
			p.now = p.now.Add(time.Minute)
			p.read(t)
			detail := c.attempt(t, c.attempts(t, p.id, "", 1, 1)[0])
			if detail.FinishReason != tc.reason || !detail.FinishedAt.Equal(*start.TestDeadline) ||
				!sameAttemptTime(detail.EffectiveDueAt, period.DueAt) || len(detail.Sections) != 2 {
				t.Fatalf("неверный срок завершения попытки: %s", builderJSON(t, detail))
			}
			a, b := detail.Sections[0], detail.Sections[1]
			if a.AnsweredCount != 1 || a.FinishReason == nil || *a.FinishReason != tc.reason ||
				b.IssuedCount != 3 || b.AnsweredCount != 0 || b.IsPassed != nil || b.PassingPercent != nil ||
				b.PassingPoints != nil || b.Score != "0.0000" || b.MaxScore != "29.6295" || b.ScorePercent != "0.00" {
				t.Fatalf("потеряны показатели разделов при тайм-ауте: %s", builderJSON(t, detail))
			}
			if tc.limit < 30 {
				if !sameAttemptTime(a.FinishedAt, start.TestDeadline) || b.StartedAt != nil || b.FinishedAt != nil ||
					b.DurationSeconds != nil || b.FinishReason != nil {
					t.Fatalf("добавлены отметки неоткрытого раздела: %s", builderJSON(t, detail))
				}
			} else if !sameAttemptTime(a.FinishedAt, start.SectionDeadline) || !sameAttemptTime(b.StartedAt, a.FinishedAt) ||
				!sameAttemptTime(b.FinishedAt, start.TestDeadline) || b.DurationSeconds == nil || *b.DurationSeconds != "15.000000" ||
				b.FinishReason == nil || *b.FinishReason != attemptTimeout {
				t.Fatalf("потерян переход по таймеру раздела: %s", builderJSON(t, detail))
			}
		})
	}
	// Противоречия в документе разделов не должны менять сводку попытки
	// или приводить к выдаче частичных подробностей в Admin и Portal.
	for name, damaged := range map[string]string{
		"InvalidSectionScore":  `jsonb_set(NEW.data, '{results,0,max_score}', '0')`,
		"WrongScoreTotal":      `jsonb_set(NEW.data, '{results,0,score}', '0')`,
		"WrongMaxTotal":        `jsonb_set(NEW.data, '{results,0,max_score}', to_jsonb(NEW.max_score + 0.0001))`,
		"MissingLegacyResults": `(NEW.data - 'results') || '{"legacy":true}'::jsonb`,
		"MissingLegacyData":    `'{"schema_version":1,"legacy":true}'::jsonb`,
	} {
		t.Run(name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.Limit = 1
			p := db.assign(t, s, assignmentPeriod{})
			start := p.send(t, attemptCommand{action: startAttempt})
			p.exec(t, `CREATE FUNCTION damage_score() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN NEW.data := `+damaged+`; RETURN NEW; END; $$;
			CREATE TRIGGER z_damage_score BEFORE UPDATE ON test_assignment_attempts
			FOR EACH ROW WHEN (NEW.status='completed') EXECUTE FUNCTION damage_score()`)
			defer p.exec(t, "DROP TRIGGER z_damage_score ON test_assignment_attempts; DROP FUNCTION damage_score()")
			p.send(t, finishStep(rightChoice))
			before := p.history(t)
			detail := testResultsPath + "/" + p.id + "/attempts/" + start.AttemptID
			checkPlayError(t, c.request(ctx, "GET", detail, nil), 500, errResultData)
			path := testResultsPath + "/" + protocolPath(p.id, start.AttemptID)
			checkPlayError(t, c.request(ctx, "GET", path, nil), 500, errResultData)
			checkPlayError(t, p.getResult(""), 500, errResultData)
			checkPlayError(t, p.getResult("/review"), 500, errResultData)
			history := questionResult[testPage[portalResultAttempt]](t, p.getResult("/attempts"), 200)
			if len(history.Items) != 1 || !history.Items[0].IsCredited || p.history(t) != before {
				t.Fatal("повреждённый раздел изменил историю попыток")
			}
		})
	}
	t.Run("MissingResults", func(t *testing.T) {
		// Имитируем потерю массива при записи одной попытки. Сводки обеих
		// попыток и подробности соседнего запуска должны остаться доступны.
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts.Limit = 2
		p := db.assign(t, s, assignmentPeriod{})
		p.exec(t, `CREATE FUNCTION drop_results() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN NEW.data := NEW.data - 'results'; RETURN NEW; END; $$;
			CREATE TRIGGER drop_results BEFORE UPDATE ON test_assignment_attempts
			FOR EACH ROW WHEN (NEW.status='completed' AND NEW.attempt_number=1) EXECUTE FUNCTION drop_results()`)
		defer p.exec(t, "DROP TRIGGER drop_results ON test_assignment_attempts; DROP FUNCTION drop_results()")
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, finishStep(wrongChoice))
		p.send(t, attemptCommand{action: nextAttempt})
		p.send(t, finishStep(rightChoice))
		rows := c.attempts(t, p.id, "", 2, 2)
		w := c.request(ctx, "GET", testResultsPath+"/"+p.id+"/attempts/"+rows[0].ID, nil)
		checkPlayError(t, w, 500, errResultData)
		w = c.request(ctx, "GET", testResultsPath+"/"+protocolPath(p.id, rows[0].ID), nil)
		checkPlayError(t, w, 500, errResultData)
		c.attempt(t, rows[1])
	})
}

// Время хранится в порядке прохождения, а итоги связываются по UUID.
// Два массива не обязаны иметь одинаковую длину при общем тайм-ауте.
func TestResultSectionMapping(t *testing.T) {
	s := storedSnapshot(t, 2)
	first, second := s.Sections[0].ID, s.Sections[1].ID
	start := attemptStartTime
	middle, end := start.Add(time.Second), start.Add(2*time.Second)
	a := resultAttempt{IssuedCount: 6, StartedAt: start, FinishedAt: end,
		resultTotals: resultTotals{FinishReason: attemptSubmitted, Score: "99999999.9999", MaxScore: "100000049.3824", ScorePercent: "100.00"}}
	counts := map[string]resultSectionCounts{first: {3, 1, 1000000197529}, second: {3, 0, 296295}}
	passed := true
	saved := func() attemptData {
		return attemptData{
			SchemaVersion: 1,
			Sections: []attemptSectionData{
				{first, start, middle, attemptTimeout}, {second, middle, end, attemptSubmitted},
			},
			Results: []attemptSectionResult{
				{second, "0.0000", "29.6295", "0.00", nil},
				{strings.ToUpper(first), "99999999.9999", "100000019.7529", "100.00", &passed},
			},
		}
	}
	got, err := a.sections(s.Sections, saved(), counts, false)
	if err != nil || len(got) != 2 || !strings.EqualFold(got[0].SectionID, first) || got[0].Score != "99999999.9999" ||
		got[1].SectionID != second || got[1].Score != "0.0000" || got[1].AnsweredCount != 0 {
		t.Fatalf("итоги не сопоставлены по UUID: %+v, %v", got, err)
	}
	for name, change := range map[string]func(*attemptData){
		"Duplicate": func(d *attemptData) { d.Results[0].SectionID = first },
		"Unknown":   func(d *attemptData) { d.Results[1].SectionID = answerID3 },
		"BadScore":  func(d *attemptData) { d.Results[0].Score = "30" },
		"WrongMaxima": func(d *attemptData) {
			// Общий максимум тот же, но по разделам он не совпадает с выдачей.
			d.Results[0].MaxScore, d.Results[1].MaxScore = "29.6296", "100000019.7528"
		},
		"BadPercent":     func(d *attemptData) { d.Results[0].ScorePercent = "100.001" },
		"MissingOutcome": func(d *attemptData) { d.Results[1].IsPassed = nil },
		"EmptyTimes":     func(d *attemptData) { d.Sections = nil },
		"MissingTime":    func(d *attemptData) { d.Sections = d.Sections[1:] },
		"WrongSection":   func(d *attemptData) { d.Sections[0].SectionID = second },
		"BadStart":       func(d *attemptData) { d.Sections[1].StartedAt = start },
		"BadFinish":      func(d *attemptData) { d.Sections[1].FinishedAt = middle },
		"EarlyDeadline":  func(d *attemptData) { d.Sections[0].FinishReason = attemptDeadline },
	} {
		data := saved()
		change(&data)
		if _, err := a.sections(s.Sections, data, counts, false); err != errResultData {
			t.Errorf("%s: не обнаружена ошибка в данных разделов", name)
		}
	}
}
