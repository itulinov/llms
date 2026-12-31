package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (p *answerSession) between(action attemptAction, key string) assignmentCommand {
	return assignmentCommand{assignmentID: p.id, requestID: key, expectedRevision: p.out.revision,
		attemptCommand: attemptCommand{action: action}}
}

// Восстанавливаем состояние в новой транзакции без подтверждения команды.
func (p *answerSession) checkState(t *testing.T) {
	t.Helper()
	store := fixtureStore(p.pool, p.out.serverTime.Sub(attemptStartTime))
	got, err := store.state(p.ctx, p.owner, p.id)
	want := *p.out
	want.acceptedAttemptID, want.acceptedRevision = "", 0
	if err != nil || !reflect.DeepEqual(got, &want) {
		t.Fatalf("после чтения изменилось состояние назначения: %+v, %v", got, err)
	}
}

func (p *answerSession) next(t *testing.T, store pgAttemptStore, key string) {
	t.Helper()
	cmd := p.between(nextAttempt, key)
	got, err := store.transact(p.ctx, p.owner, cmd)
	if err != nil || got.replayed || got.status != "in_progress" || got.revision != p.out.revision+1 ||
		got.acceptedRevision != got.revision || got.attemptID == "" || got.attemptID == p.attemptID ||
		got.acceptedAttemptID != got.attemptID || got.assignment.AttemptNumber != p.out.assignment.AttemptNumber+1 ||
		got.assignment.IsFinal || got.assignment.CanStartNext || got.assignment.NextAttemptAt != nil ||
		got.state == nil || got.state.AnsweredCount != 0 || got.state.Answer != nil ||
		got.result != nil || got.creditedResult != nil {
		t.Fatalf("не запущена новая независимая попытка: %+v, %v", got, err)
	}
	checkPlayerSecrets(t, builderJSON(t, got.state), false, false)
	p.out, p.attemptID = got, got.attemptID
	p.checkState(t)
	repeat, err := store.transact(p.ctx, p.owner, cmd)
	if err != nil || !repeat.replayed || repeat.acceptedAttemptID != got.attemptID ||
		repeat.revision != got.revision || !reflect.DeepEqual(repeat.state, got.state) {
		t.Fatalf("повтор next_attempt не подтвердил исходный запуск: %v", err)
	}
}

func testStoredSeries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name, policy, first, second string
		credited                    int
	}{
		{"Best", "best", rightChoice, wrongChoice, 1},
		{"Tie", "best", rightChoice, rightChoice, 1},
		{"Last", "last", rightChoice, wrongChoice, 2},
		{"StopOnPass", "best", wrongChoice, rightChoice, 2},
		{"Diagnostic", "best", rightChoice, wrongChoice, 1},
		{"Hidden", "best", rightChoice, wrongChoice, 1},
		{"FeedbackOnly", "best", wrongChoice, rightChoice, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			data := &s.Test.Data
			settings := data.Attempts
			settings.Limit, settings.ResultPolicy, settings.AllowAfterPass = 2, tc.policy, true
			switch tc.name {
			case "StopOnPass":
				settings.Limit, settings.AllowAfterPass = 3, false
			case "Diagnostic":
				data.PassingMode, data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
				settings.AllowAfterPass = false
			case "Hidden":
				data.Results.ShowResult = false
			case "FeedbackOnly":
				data.Results = testResults{ShowResult: true, ShowFeedback: true}
			}
			p := startAnswerSession(t, ctx, pool, s)
			firstID := p.attemptID
			for _, action := range []attemptAction{nextAttempt, finalizeAssignment} {
				if _, err := fixtureStore(pool, 0).transact(ctx, p.owner, p.between(action, answerID2)); !errors.Is(err, errNextAttemptUnavailable) {
					t.Fatalf("во время попытки разрешена команда %s", action)
				}
			}
			p.out = p.finish(t, time.Second, p.request(finishStep(tc.first)))
			if p.out.status != "in_progress" || !p.out.assignment.CanStartNext || p.out.assignment.IsFinal ||
				p.out.assignment.AttemptsRemaining != settings.Limit-1 || p.out.assignment.NextAttemptAt != nil ||
				len(p.out.result.Sections) != 0 {
				t.Fatal("после завершения без интервала ожидался немедленный повтор")
			}
			p.checkState(t)
			checkPlayerSecrets(t, builderJSON(t, p.out.result), false, false)
			checkPlayerSecrets(t, builderJSON(t, p.out.creditedResult), false, false)
			if !data.Results.ShowResult {
				if p.out.creditedResult != nil {
					t.Fatal("раскрыт промежуточный зачёт")
				}
				checkBuilderJSON(t, p.out.result, `{"completion_message":"Готово"}`)
			} else if got := p.out.creditedResult; got == nil || got.AttemptNumber != 1 ||
				len(got.Sections) != 0 || !reflect.DeepEqual(got.playerTotals, p.out.result.playerTotals) {
				t.Fatal("преждевременный разбор или потеря промежуточного результата")
			}
			p.next(t, fixtureStore(pool, time.Second), answerID2)
			var ok bool
			err := pool.QueryRow(ctx, `SELECT credited_attempt_id=$2 AND score IS NULL AND finished_at IS NULL
				AND next_attempt_at IS NULL AND attempts_started=2 FROM test_assignments WHERE id=$1`,
				p.id, firstID).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("новый запуск изменил зачёт: %v", err)
			}
			p.out = p.finish(t, 3*time.Second, p.request(finishStep(tc.second)))
			p.checkState(t)
			if p.out.status != "completed" || !p.out.assignment.IsFinal || p.out.assignment.CanStartNext ||
				p.out.assignment.AttemptsRemaining != 0 || len(p.out.result.Sections) != 0 {
				t.Fatal("после исчерпания лимита или успеха не закрыто назначение")
			}
			if _, err := fixtureStore(pool, 4*time.Second).transact(ctx, p.owner, p.between(nextAttempt, answerID3)); !errors.Is(err, errAttemptClosed) {
				t.Fatalf("после окончательного завершения доступен повтор: %v", err)
			}
			wantCorrect := []string{tc.first, tc.second}[tc.credited-1] == rightChoice
			diagnostic := tc.name == "Diagnostic"
			err = pool.QueryRow(ctx, `SELECT c.attempt_number=$2 AND a.finished_at=$3 AND a.started_at=$4
				AND a.valid_until=c.finished_at+interval '8760 hours' AND a.score=c.score AND a.max_score=c.max_score
				AND a.score_percent=c.score_percent AND (a.score=a.max_score)=$5 AND a.grade=c.grade
				AND (a.is_passed IS NULL)=$6 AND c.is_diagnostic=$6 AND a.next_timeout_at IS NULL
				AND (SELECT count(*)=2 AND count(DISTINCT b.id)=2 AND count(DISTINCT b.item_id)=1
					AND bool_and(e.answer=b.answer AND b.score=e.score AND b.score=p.score AND p.status='completed'
						AND b.is_correct=CASE p.attempt_number WHEN 1 THEN $7::boolean ELSE $8::boolean END)
					FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
					JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE p.assignment_id=a.id)
				FROM test_assignments a JOIN test_assignment_attempts c ON c.id=a.credited_attempt_id WHERE a.id=$1`,
				p.id, tc.credited, p.out.serverTime, attemptStartTime, wantCorrect, diagnostic,
				tc.first == rightChoice, tc.second == rightChoice).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("нарушена история, итог или срок действия: %v", err)
			}
			credit, last := p.out.creditedResult, p.out.result
			if !data.Results.ShowResult {
				if credit != nil {
					t.Fatal("раскрыт номер лучшего запуска")
				}
				checkBuilderJSON(t, last, `{"completion_message":"Готово"}`)
				return
			}
			if credit == nil || credit.AttemptNumber != tc.credited || len(credit.Sections) != 1 ||
				len(credit.Sections[0].Review) != 1 || (credit.IsPassed == nil) != diagnostic || (last.IsPassed == nil) != diagnostic {
				t.Fatal("неверный зачёт, разбор или диагностический статус")
			}
			review := credit.Sections[0].Review[0]
			if tc.name == "FeedbackOnly" {
				checkPlayerSecrets(t, builderJSON(t, credit), false, true)
				if review.playerSolution != nil || credit.Score != "" || last.MaxScore != "" || credit.ScorePercent != "" || last.Grade != "" {
					t.Fatal("выданы скрытые поля результата")
				}
			} else if *review.IsCorrect != wantCorrect || (review.Answer.OptionID == answerID1) != wantCorrect ||
				(last.ScorePercent == "100.00") != (tc.second == rightChoice) || (credit.ScorePercent == "100.00") != wantCorrect {
				t.Fatal("перепутаны попытки в разборе или итоговых показателях")
			}
		})
	}
}

func testRepeatWindow(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	const ready = 10 * time.Second
	for _, tc := range []struct {
		name, policy string
		due          time.Duration
	}{
		{"Interval", "require_full_time", 20 * time.Second},
		{"NoWindow", "require_full_time", 20*time.Second - time.Microsecond},
		{"DueAtInterval", "hard", ready},
		{"WindowClosed", "require_full_time", 21 * time.Second},
		{"DuringPreparation", "soft", 11 * time.Second},
		{"Soft", "soft", 11 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.DeadlinePolicy, s.Test.Data.Attempts.IntervalSeconds = tc.policy, 8
			s.Test.ResultValidityDays = nil
			f := seedAssignment(t, ctx, pool, s, false)
			limit := 10
			due := attemptStartTime.Add(tc.due)
			f.setWindow(t, ctx, pool, attemptStartTime, due, &limit)
			start, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
			if err != nil {
				t.Fatal(err)
			}
			f.attemptID = start.attemptID
			p := &answerSession{ctx, pool, f, start}
			p.out = p.finish(t, 2*time.Second, p.request(finishStep(wrongChoice)))
			p.checkState(t)
			if tc.name == "NoWindow" || tc.name == "DueAtInterval" {
				if !p.out.assignment.IsFinal || p.out.assignment.NextAttemptAt != nil || p.out.status != "completed" {
					t.Fatal("оставлено ожидание заведомо недоступного запуска")
				}
				return
			}
			nextAt := attemptStartTime.Add(ready)
			if p.out.assignment.CanStartNext || !sameAttemptTime(p.out.assignment.NextAttemptAt, &nextAt) {
				t.Fatal("неверное начало интервала")
			}
			cmd := p.between(nextAttempt, answerID2)
			early, err := fixtureStore(pool, ready-time.Microsecond).transact(ctx, p.owner, cmd)
			if !errors.Is(err, errNextAttemptUnavailable) || early.revision != p.out.revision || early.acceptedRevision != 0 {
				t.Fatalf("повтор до конца интервала: %+v, %v", early, err)
			}
			closeAt := due
			if tc.policy == "require_full_time" {
				closeAt = due.Add(-10*time.Second + time.Microsecond)
			}
			store := fixtureStore(pool, ready)
			current, err := store.state(ctx, p.owner, p.id)
			if err != nil || current.revision != p.out.revision || !current.assignment.CanStartNext ||
				current.assignment.NextAttemptAt != nil || !sameAttemptTime(current.assignment.StartBefore, &closeAt) {
				t.Fatalf("окончание интервала изменило редакцию или срок: %v", err)
			}
			if tc.name == "WindowClosed" || tc.name == "DuringPreparation" {
				if tc.name == "DuringPreparation" {
					now := nextAt
					store.now = func() time.Time { at := now; now = due; return at }
					p.out, err = store.transact(ctx, p.owner, cmd)
					if !errors.Is(err, errAssignmentRevision) {
						t.Fatalf("не отклонена запоздалая команда: %v", err)
					}
				} else {
					p.out, err = fixtureStore(pool, time.Hour).state(ctx, p.owner, p.id)
					if err != nil {
						t.Fatal(err)
					}
				}
				if p.out.status != "completed" || p.out.acceptedRevision != 0 || p.out.revision != current.revision+1 {
					t.Fatal("после закрытия окна не зафиксирован единственный переход")
				}
				p.checkState(t)
				var ok bool
				err = pool.QueryRow(ctx, `SELECT finished_at=$2 AND attempts_started=1 AND valid_until IS NULL
					AND next_attempt_at IS NULL AND next_timeout_at IS NULL AND last_activity_at=$3
					AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)=2
					FROM test_assignments a WHERE id=$1`, p.id, closeAt, attemptStartTime.Add(2*time.Second)).Scan(&ok)
				if err != nil || !ok {
					t.Fatalf("время закрытия или число принятых команд неверно: %v", err)
				}
				return
			}
			p.next(t, store, answerID2)
			if !p.out.testDeadline.Equal(nextAt.Add(10 * time.Second)) {
				t.Fatal("повтор не учёл индивидуальный лимит")
			}
			// При soft срок назначения уже прошёл, таймер ещё действует.
			p.out = p.finish(t, 12*time.Second, p.request(finishStep(wrongChoice)))
			if !p.out.assignment.IsFinal || p.out.creditedResult.AttemptNumber != 1 {
				t.Fatal("после второй попытки оставлено недоступное окно")
			}
		})
	}
}

func testStoredFinalize(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
	}{
		{"Waiting", 35 * time.Second},
		{"Ready", 50 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.IntervalSeconds = 10
			s.Test.CompletionPeriodDays = nil
			p := startAnswerSession(t, ctx, pool, s)
			store := fixtureStore(pool, tc.elapsed)
			var err error
			p.out, err = store.state(ctx, p.owner, p.id)
			if err != nil || p.out.assignment.CanStartNext != (tc.name == "Ready") || p.out.assignment.StartBefore != nil ||
				tc.name == "Waiting" && !p.out.assignment.NextAttemptAt.Equal(attemptStartTime.Add(40*time.Second)) {
				t.Fatalf("интервал не отсчитан от тайм-аута раздела: %v", err)
			}
			cmd := p.between(finalizeAssignment, answerID3)
			done, err := store.transact(ctx, p.owner, cmd)
			if err != nil || done.replayed || done.acceptedRevision != p.out.revision+1 || done.acceptedAttemptID != "" ||
				done.status != "completed" || !done.assignment.IsFinal || done.assignment.AttemptsRemaining != 0 ||
				done.assignment.NextAttemptAt != nil || len(done.creditedResult.Sections) != 1 {
				t.Fatalf("назначение не закрыто по finalize: %+v, %v", done, err)
			}
			p.out = done
			p.checkState(t)
			again, err := fixtureStore(pool, time.Hour).transact(ctx, p.owner, cmd)
			if err != nil || !again.replayed || again.revision != done.revision ||
				!reflect.DeepEqual(again.creditedResult, done.creditedResult) {
				t.Fatalf("повтор finalize изменил результат: %v", err)
			}
			var ok bool
			err = pool.QueryRow(ctx, `SELECT finished_at=$2 AND last_activity_at=$2 AND finish_reason='timeout'
				AND valid_until=$3 AND next_attempt_at IS NULL AND next_timeout_at IS NULL AND credited_attempt_id=$4
				AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id AND action='finalize')=1
				FROM test_assignments a WHERE id=$1`, p.id, done.serverTime,
				attemptStartTime.Add(30*time.Second).AddDate(0, 0, 365), p.attemptID).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("finalize продлил срок действия или изменил попытку: %v", err)
			}
		})
	}
}

func testRepeatSelection(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name         string
		reselect     bool
		shuffle      variantShuffle
		wantOptional int
		wantCredit   int
	}{
		{"Fixed", false, rotateVariant, 1, 1},
		{"Coincidence", true, keepVariantOrder, 1, 1},
		{"DifferentMaxima", true, rotateVariant, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := variantSnapshotV3(t, tc.reselect)
			s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
			s.Sections = s.Sections[:1]
			part := &s.Sections[0]
			part.OrderMode = "sequential"
			// В обоих вариантах видны 75,00%. Выбор определяют точные
			// доли 3/4,0001 и 3/4, а при равенстве остаётся ранняя попытка.
			for i, cost := range []testNumber{"3", "1.0001", "1"} {
				item := &part.Items[i]
				item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
			}
			choice := &part.Items[0]
			*choice.Question.Data.Settings.ShuffleAnswers = true
			questionID := creationID("question", t.Name(), "attempt").String()
			choice.QuestionID, choice.Question.ID = questionID, questionID
			if _, err := pool.Exec(ctx, "INSERT INTO questions(id,title) VALUES ($1,'Вопрос')", questionID); err != nil {
				t.Fatal(err)
			}
			f := seedAssignment(t, ctx, pool, s, false)
			store := fixtureStore(pool, 0)
			store.shuffle = keepVariantOrder
			start, err := store.start(ctx, f.owner, f.id, answerID1, f.revision)
			if err != nil {
				t.Fatal(err)
			}
			f.attemptID = start.attemptID
			p := &answerSession{ctx, pool, f, start}
			p.send(t, 1, answerStep(rightChoice))
			p.out = p.finish(t, 2*time.Second, p.request(finishStep("null")))
			for query, id := range map[string]string{
				"UPDATE collaborators SET lastname='Новая фамилия' WHERE id=$1":                    f.owner,
				"UPDATE tests SET name='Архив', status='archive' WHERE id=$1":                      s.Test.ID,
				"UPDATE questions SET content='Другая формулировка', status='archive' WHERE id=$1": questionID,
			} {
				if tag, err := pool.Exec(ctx, query, id); err != nil || tag.RowsAffected() != 1 {
					t.Fatalf("не выполнена правка %s: %v", query, err)
				}
			}
			store = fixtureStore(pool, 10*time.Second)
			store.shuffle = tc.shuffle
			p.next(t, store, answerID2)
			state := p.out.state
			if state.Name != start.state.Name || state.Question.Content != start.state.Question.Content ||
				reflect.DeepEqual(state.Question.Options, start.state.Question.Options) != (tc.name == "Coincidence") ||
				*state.AnswerLocked || *state.AttemptsUsed != 0 || *state.AttemptsRemaining != 2 ||
				!p.out.testDeadline.Equal(start.testDeadline.Add(10*time.Second)) ||
				!p.out.sectionDeadline.Equal(start.sectionDeadline.Add(10*time.Second)) {
				t.Fatal("у повторного запуска неверный снимок, порядок ответов, сроки или счётчики")
			}
			p.send(t, 11, answerStep(rightChoice))
			second := p.send(t, 12, moveStep(2, "null"))
			if second.Question.ItemID != part.Items[tc.wantOptional].ID {
				t.Fatal("нарушена настройка повторной выборки")
			}
			p.out = p.finish(t, 13*time.Second, p.request(finishStep("null")))
			p.checkState(t)
			credit := p.out.creditedResult
			if credit.AttemptNumber != tc.wantCredit || p.out.result.ScorePercent != "75.00" || credit.ScorePercent != "75.00" ||
				credit.Sections[0].Review[1].ItemID != second.Question.ItemID {
				t.Fatalf("неверная попытка при равных отображаемых процентах: %+v", credit)
			}
			var ok bool
			err = pool.QueryRow(ctx, `SELECT a.started_at=$2 AND a.effective_due_at=$3 AND a.collaborator_fullname='Участник'
				AND a.score=3 AND a.max_score=CASE WHEN $4::int=1 THEN 4.0001 ELSE 4 END AND c.attempt_number=$4
				AND (SELECT count(*) FROM test_assignment_answers WHERE assignment_id=a.id)=4
				FROM test_assignments a JOIN test_assignment_attempts c ON c.id=a.credited_attempt_id WHERE a.id=$1`,
				p.id, attemptStartTime, attemptStartTime.AddDate(0, 0, 7), tc.wantCredit).Scan(&ok)
			if err != nil || !ok {
				t.Fatalf("изменился кадровый снимок, срок или максимум варианта: %v", err)
			}
		})
	}

	t.Run("QuestionTimer", func(t *testing.T) {
		s := storedSnapshot(t, 3)
		s.Sections = s.Sections[:1]
		s.Sections[0].Items = s.Sections[0].Items[2:]
		seconds := 5
		s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
		p := startAnswerSession(t, ctx, pool, s)
		p.send(t, 1, answerStep(`{"text":"Ошибка"}`))
		expired, err := fixtureStore(pool, 5*time.Second).state(ctx, p.owner, p.id)
		if err != nil || !*expired.state.TimeExpired {
			t.Fatalf("таймер первого вопроса не сработал: %v", err)
		}
		p.out = expired
		p.out = p.finish(t, 6*time.Second, p.request(finishStep("null")))
		p.next(t, fixtureStore(pool, 7*time.Second), answerID2)
		if !p.out.questionDeadline.Equal(attemptStartTime.Add(12*time.Second)) ||
			*p.out.state.TimeExpired || *p.out.state.AnswerLocked || *p.out.state.AttemptsUsed != 0 {
			t.Fatal("истечение индивидуального срока перенесено в новый вариант")
		}
		p.send(t, 8, answerStep(`{"text":"Учебник"}`))
		p.out = p.finish(t, 9*time.Second, p.request(finishStep("null")))
		p.checkState(t)
		review := p.out.creditedResult.Sections[0].Review[0]
		if p.out.creditedResult.AttemptNumber != 2 || review.Answer.Text != "Учебник" ||
			len(review.CorrectConditions) != 2 || review.Explanation == "" || len(review.CorrectAnswers) != 0 {
			t.Fatal("не выдан разрешённый разбор условий засчитанного ответа")
		}
	})
}

// Успех по обязательному разделу важнее доли баллов. Третья попытка
// проверяет, что между запусками сохранён весь результат второй.
func testStoredPassPriority(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 3)
	s.Test.Data.Attempts.AllowAfterPass = true
	for i, cost := range []testNumber{"1", "9"} {
		part := &s.Sections[i]
		part.Items = part.Items[:1]
		item := &part.Items[0]
		item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
		item.MaxAnswerAttempts, item.EffectiveMaxAnswerAttempts = nil, 1
		if i == 1 {
			one := 1
			item.MaxAnswerAttempts = &one
		}
	}
	p := startAnswerSession(t, ctx, pool, s)
	for i, answers := range [][2]string{{wrongChoice, `{"value":-50}`}, {rightChoice, "null"}, {wrongChoice, `{"value":-50}`}} {
		if i > 0 {
			p.next(t, fixtureStore(pool, time.Duration(3*i)*time.Second), []string{answerID2, answerID3}[i-1])
		}
		p.send(t, 3*i+1, sectionStep(answers[0]))
		p.out = p.finish(t, time.Duration(3*i+2)*time.Second, p.request(finishStep(answers[1])))
		p.checkState(t)
		credit := p.out.creditedResult
		if credit.AttemptNumber != min(i+1, 2) || *credit.IsPassed != (i > 0) ||
			(*p.out.result.IsPassed != (i == 1)) || (p.out.result.ScorePercent == "90.00") != (i != 1) {
			t.Fatalf("после попытки %d неверно выбран зачёт: %+v", i+1, credit)
		}
		if i < 2 && len(credit.Sections) != 0 {
			t.Fatal("разбор выдан до последней попытки")
		}
	}
	c := p.out.creditedResult
	if !p.out.assignment.IsFinal || c.ScorePercent != "10.00" || c.Sections[0].Score != "1.0000" ||
		c.Sections[1].Score != "0.0000" || c.Sections[1].Review[0].Answer != nil {
		t.Fatal("результат назначения объединил разные запуски")
	}
}

// Изменения сроков вносим отдельными транзакциями. Движок каждый раз
// восстанавливает состояние из БД, включая разбор первой попытки при best.
func testExtendedDeadlines(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := singleQuestionAssignment(t)
	s.Test.Data.DeadlinePolicy = "hard"
	settings := s.Test.Data.Attempts
	settings.Limit, settings.AllowAfterPass, settings.IntervalSeconds = 2, true, 3
	f := seedAssignment(t, ctx, pool, s, false)
	// guard_test_assignment проверяет срок относительно часов PostgreSQL.
	var start time.Time
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp() + interval '1 minute'").Scan(&start); err != nil {
		t.Fatal(err)
	}
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	limit := 20
	f.setWindow(t, ctx, pool, start, at(8), &limit)
	now := start
	store := pgAttemptStore{pool: pool, now: func() time.Time { return now }}
	first, err := store.start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || !sameAttemptTime(first.testDeadline, attemptTimestamp(at(8))) {
		t.Fatalf("неверный срок первой попытки: %+v, %v", first, err)
	}
	f.attemptID = first.attemptID
	checkTimeoutRows(t, ctx, pool, `SELECT effective_due_at=$2 AND expires_at=$2
		FROM test_assignment_attempts WHERE id=$1`, f.attemptID, at(8))
	p := &answerSession{ctx, pool, f, first}
	extend := func(second, due, timeout int) {
		t.Helper()
		now = at(second)
		previous := p.out
		_, err := pool.Exec(ctx, `WITH changed AS (
			UPDATE test_assignments SET due_at=$2, effective_due_at=$2, next_timeout_at=$3,
				expires_at=CASE WHEN expires_at IS NOT NULL THEN $3::timestamptz END
			WHERE id=$1 RETURNING id, effective_due_at, expires_at)
			UPDATE test_assignment_attempts p SET effective_due_at=a.effective_due_at, expires_at=a.expires_at
			FROM changed a WHERE p.assignment_id=a.id AND p.status='in_progress'`, f.id, at(due), at(timeout))
		if err != nil {
			t.Fatal(err)
		}
		p.out, err = store.state(ctx, f.owner, f.id)
		if err != nil || p.out.revision != previous.revision+1 || p.out.attemptID != previous.attemptID ||
			!reflect.DeepEqual(p.out.state, previous.state) || !sameAttemptTime(p.out.sectionDeadline, previous.sectionDeadline) ||
			!sameAttemptTime(p.out.questionDeadline, previous.questionDeadline) {
			t.Fatalf("после продления изменилось прохождение: %+v, %v", p.out, err)
		}
		if p.out.attemptID != "" && !sameAttemptTime(p.out.testDeadline, attemptTimestamp(at(timeout))) {
			t.Fatalf("окончание попытки %v вместо %v", p.out.testDeadline, at(timeout))
		}
	}
	extend(1, 10, 10)
	extend(2, 12, 12)
	p.out = p.finish(t, at(5).Sub(attemptStartTime), p.request(finishStep(rightChoice)))
	extend(6, 16, 16)
	if !sameAttemptTime(p.out.assignment.NextAttemptAt, attemptTimestamp(at(8))) {
		t.Fatal("продление сбросило интервал повтора")
	}
	now = at(13)
	ready, err := store.state(ctx, f.owner, f.id)
	if err != nil || !ready.assignment.CanStartNext || !sameAttemptTime(ready.assignment.StartBefore, attemptTimestamp(at(16))) {
		t.Fatalf("не восстановлено продлённое окно запуска: %+v, %v", ready, err)
	}
	p.next(t, store, answerID2)
	checkTimeoutRows(t, ctx, pool, `SELECT effective_due_at=$2 AND expires_at=$2
		FROM test_assignment_attempts WHERE id=$1`, p.attemptID, at(16))
	// Дальнейшее продление не сдвигает индивидуальный лимит от второго запуска.
	extend(14, 40, 33)
	p.out = p.finish(t, at(17).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
	p.checkState(t)
	credit := p.out.creditedResult
	if p.out.status != "completed" || credit == nil || credit.AttemptNumber != 1 || credit.ScorePercent != "100.00" ||
		len(credit.Sections) != 1 || len(credit.Sections[0].Review) != 1 || credit.Sections[0].Review[0].Answer == nil ||
		credit.Sections[0].Review[0].Answer.OptionID != answerID1 {
		t.Fatal("после продлений потерян разбор лучшей попытки")
	}
	checkTimeoutRows(t, ctx, pool, `SELECT a.credited_attempt_id=p.id AND p.effective_due_at=$3 AND p.expires_at=$3
		AND q.effective_due_at=$4 AND q.expires_at=$5 AND a.effective_due_at=$4
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_attempts q ON q.assignment_id=a.id AND q.attempt_number=2
		WHERE a.id=$1 AND p.id=$2`, f.id, first.attemptID, at(12), at(40), at(33))
}
