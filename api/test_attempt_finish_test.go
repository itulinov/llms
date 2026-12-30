package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func finishStep(answer string) attemptCommand {
	return attemptCommand{action: finishAttempt, answer: []byte(answer)}
}

func (p *answerSession) finish(t *testing.T, elapsed time.Duration, cmd assignmentCommand) *assignmentReceipt {
	t.Helper()
	out, err := fixtureStore(p.pool, elapsed).transact(p.ctx, p.owner, cmd)
	if err != nil || out.replayed || out.acceptedAttemptID != p.attemptID || out.acceptedRevision != p.out.revision+1 ||
		out.revision != out.acceptedRevision || out.state != nil || out.attemptID != "" {
		t.Fatalf("завершение не подтверждено: %+v, %v", out, err)
	}
	return out
}

func testStoredFinish(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	p := startAnswerSession(t, ctx, pool, s)
	p.send(t, 1, moveStep(2, wrongChoice))
	p.send(t, 2, moveStep(1, "null"))
	// До миграции у пропуска могла отсутствовать оценка даже после перехода.
	if _, err := pool.Exec(ctx, "UPDATE test_assignment_answers SET score=NULL WHERE attempt_id=$1 AND position=2", p.attemptID); err != nil {
		t.Fatal(err)
	}
	p.reject(t, finishStep(`{"option_id":"`+answerID3+`"}`), "answer.option_id")
	cmd := p.request(finishStep(rightChoice))
	// Последняя допустимая микросекунда перед закрытием раздела.
	done := p.finish(t, 30*time.Second-time.Nanosecond, cmd)
	when := attemptStartTime.Add(30*time.Second - time.Microsecond)
	if done.assignment.AttemptLimit != 1 || !done.assignment.IsFinal || done.creditedResult != nil ||
		len(done.result.Sections) != 1 || !*done.result.Sections[0].Review[0].IsCorrect {
		t.Fatal("у теста версии 1 ожидался единственный результат с разбором")
	}
	if done.status != "completed" || done.serverTime != when {
		t.Fatal("не зафиксировано ручное завершение до границы раздела")
	}
	late := fixtureStore(pool, 2*time.Minute)
	again, err := late.transact(ctx, p.owner, cmd)
	if err != nil || !again.replayed || again.revision != done.revision || again.acceptedRevision != done.revision ||
		again.acceptedAttemptID != p.attemptID || again.state != nil {
		t.Fatalf("повтор после потери подтверждения: %+v, %v", again, err)
	}
	cmd.answer = []byte(wrongChoice)
	if _, err := late.transact(ctx, p.owner, cmd); !errors.Is(err, errAssignmentRequest) {
		t.Fatalf("разрешена подмена последнего ответа: %v", err)
	}
	cmd.requestID, cmd.expectedRevision = answerID3, done.revision
	for _, action := range []attemptAction{finishAttempt, submitAnswer, moveQuestion} {
		cmd.action = action
		if action == moveQuestion {
			cmd.position = 2
		}
		if _, err := late.transact(ctx, p.owner, cmd); !errors.Is(err, errAttemptClosed) {
			t.Fatalf("после завершения разрешена команда %s: %v", action, err)
		}
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT a.revision=$2 AND p.revision=4 AND p.status='completed'
		AND p.finished_at=$3 AND p.finish_reason='submitted' AND p.last_activity_at=$3 AND a.last_activity_at=$3
		AND p.score=99999999.9999 AND p.max_score=100000019.7529 AND p.score_percent=100 AND p.is_passed
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id AND action='finish')=1
		AND (SELECT count(*) FROM test_assignment_answers b WHERE b.attempt_id=p.id AND b.position>1
			AND b.score=0 AND b.answer IS NULL AND b.is_correct IS NULL AND b.answered_at IS NULL
			AND (b.started_at IS NULL)=(b.position=3))=2
		AND (SELECT count(*)=2 AND bool_and(b.position=1 AND e.event_type='submitted' AND e.attempt_number IS NULL
			AND CASE e.sequence_number WHEN 1 THEN NOT e.is_correct AND e.score=0
				WHEN 2 THEN e.is_correct AND e.score=b.max_score AND e.answer=b.answer AND e.answered_at=$3 END)
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE b.attempt_id=p.id)
		FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id WHERE p.id=$1`,
		p.attemptID, done.revision, when).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("потеряны правка, история, нули за пропуски или время завершения: %v", err)
	}
}

func testStoredFinishNull(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Run("ClearSingle", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := startAnswerSession(t, ctx, pool, s)
		p.send(t, 1, moveStep(2, rightChoice))
		p.send(t, 2, moveStep(1, "null"))
		done := p.finish(t, 3*time.Second, p.request(finishStep("null")))
		var valid bool
		err := pool.QueryRow(ctx, `SELECT p.score=0 AND b.score=0 AND b.answer IS NULL AND b.is_correct IS NULL
			AND b.answered_at IS NULL AND e.event_type='cleared' AND e.answered_at=$2
			FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
			JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
			WHERE p.id=$1 AND b.position=1 AND e.sequence_number=2`, p.attemptID, done.serverTime).Scan(&valid)
		if err != nil || !valid {
			t.Fatalf("очистка при завершении не учтена в результате или истории: %v", err)
		}
	})
	t.Run("KeepMultiple", func(t *testing.T) {
		s := storedSnapshot(t, 3)
		s.Sections = s.Sections[:1]
		s.Test.Data.Attempts.AllowAfterPass = true
		p := startAnswerSession(t, ctx, pool, s)
		p.send(t, 1, answerStep(wrongChoice))
		p.reject(t, finishStep(rightChoice), "answer")
		p.send(t, 2, answerStep(rightChoice))
		cmd := p.request(finishStep("null"))
		done := p.finish(t, 3*time.Second, cmd)
		cmd.requestID, cmd.expectedRevision = answerID3, done.revision
		if _, err := fixtureStore(pool, 4*time.Second).transact(ctx, p.owner, cmd); !errors.Is(err, errAttemptClosed) {
			t.Fatalf("повторное завершение при открытом назначении: %v", err)
		}
		var valid bool
		err := pool.QueryRow(ctx, `SELECT a.status='in_progress' AND a.revision=$2 AND a.last_activity_at=$3
			AND p.status='completed' AND p.last_activity_at=$3 AND p.score=b.max_score AND b.score=p.score
			AND b.is_correct AND b.attempts_used=2 AND b.answered_at=$4
			AND (SELECT count(*) FROM test_answer_attempts WHERE assignment_answer_id=b.id)=2
			FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id
			JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE p.id=$1 AND b.position=1`,
			p.attemptID, done.revision, done.serverTime, attemptStartTime.Add(2*time.Second)).Scan(&valid)
		if err != nil || !valid {
			t.Fatalf("завершение изменило число отправок или результат вопроса: %v", err)
		}
	})
}

func testStoredFinishResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	yes, no := true, false
	half, five, higher := testNumber("50"), testNumber("5.0000"), testNumber("5.0001")
	for _, tc := range []struct {
		name, mode      string
		percent, points *testNumber
		requireAll      bool
		passed          *bool
	}{
		{"Diagnostic", "none", nil, nil, false, nil},
		{"SectionsOnly", "none", nil, nil, true, &no},
		{"PercentEqual", "percent", &half, nil, false, &yes},
		{"PercentWithSections", "percent", &half, nil, true, &no},
		{"PointsEqual", "points", nil, &five, false, &yes},
		{"PointsShort", "points", nil, &higher, false, &no},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 3)
			test := &s.Test
			test.Data.Results, test.Data.Attempts.Limit = testResults{}, 1
			test.Data.RequireAllSections = tc.requireAll
			test.Data.PassingMode, test.PassingPercent, test.PassingPoints = tc.mode, tc.percent, tc.points
			test.Data.GradingScale.Boundaries[1].Percent = half
			first, second := &s.Sections[0], &s.Sections[1]
			// Выборка из трёх вопросов. Любой второй вопрос имеет одну стоимость.
			count := 2
			first.SelectionMode, first.SelectionCount, first.PassingPercent = "random", &count, &half
			second.Items = second.Items[:2]
			second.Data.SchemaVersion, second.Data.PassingMode = 2, "points"
			low, high := testNumber("2.4999"), testNumber("2.5001")
			second.PassingPoints = &high
			for i, costs := range [][]testNumber{{low, high, high}, {high, low}} {
				for j, cost := range costs {
					item := &s.Sections[i].Items[j]
					item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
				}
			}
			p := startAnswerSession(t, ctx, pool, s)
			p.reject(t, finishStep("null"), "action")
			p.send(t, 1, answerStep(rightChoice))
			p.send(t, 2, sectionStep("null"))
			done := p.finish(t, 3*time.Second, p.request(finishStep(`{"value":-50}`)))
			var valid bool
			var data attemptData
			err := pool.QueryRow(ctx, `SELECT status='completed' AND issued_count=4 AND score=5 AND max_score=10
				AND score_percent=50 AND is_passed IS NOT DISTINCT FROM $2::boolean AND is_diagnostic=($2 IS NULL)
				AND grade='Зачёт' AND (SELECT count(score)=4 AND count(answer)=2 AND count(started_at)=2
					AND sum(score)=5 AND sum(max_score)=10 FROM test_assignment_answers WHERE attempt_id=p.id),
				data FROM test_assignment_attempts p WHERE id=$1`, p.attemptID, tc.passed).Scan(&valid, &data)
			if err != nil || !valid || done.status != "completed" {
				t.Fatalf("неверный итог выданной выборки при скрытом результате: %v", err)
			}
			// Обе доли отображаются как 50%, но у первого раздела 49,998%.
			want := []attemptSectionResult{
				{first.ID, "2.4999", "5.0000", "50.00", &no},
				{second.ID, "2.5001", "5.0000", "50.00", &yes},
			}
			boundary := attemptStartTime.Add(2 * time.Second)
			if !reflect.DeepEqual(data.Results, want) || len(data.Sections) != 2 ||
				data.Sections[0].FinishReason != attemptSubmitted || !data.Sections[0].FinishedAt.Equal(boundary) ||
				!data.Sections[1].StartedAt.Equal(boundary) || !data.Sections[1].FinishedAt.Equal(done.serverTime) ||
				data.Sections[1].FinishReason != attemptSubmitted {
				t.Fatalf("неверны баллы, пороги или границы разделов: %s", builderJSON(t, data))
			}
		})
	}
}

func testStoredFinishTimers(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name                 string
		limit, due, question int
		reason               attemptFinishReason
	}{
		{"AllEqual", 5, 5, 5, attemptDeadline},
		{"EarlierQuestion", 5, 9, 4, attemptTimeout},
		{"LastSection", 9, 12, 5, attemptTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			seconds := 5
			first := &s.Sections[0]
			first.TimeLimitSeconds = &seconds
			settings := &first.Items[0].Question.Data.Settings
			settings.TimeLimitSeconds = &tc.question
			s.Test.Data.DeadlinePolicy = "hard"
			s.Test.Data.GradingScale.Enabled = false
			last := tc.limit > seconds
			if last {
				s.Sections = s.Sections[:1]
				zero := testNumber("0")
				first.PassingPercent = &zero
			} else {
				settings.MaxAttempts = 2
			}
			f := seedAssignment(t, ctx, pool, s, false)
			start := attemptStartTime
			f.setWindow(t, ctx, pool, start, start.Add(time.Duration(tc.due)*time.Second), &tc.limit)
			out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
			if err != nil {
				t.Fatal(err)
			}
			f.attemptID = out.attemptID
			p := answerSession{ctx, pool, f, out}
			activity := start
			eventCount := 0
			elapsed := 5 * time.Second
			action := finishStep(rightChoice)
			if !last {
				p.send(t, 1, answerStep(wrongChoice))
				activity, eventCount = start.Add(time.Second), 1
				action = answerStep(rightChoice)
				elapsed = time.Minute
			}
			store := fixtureStore(pool, elapsed)
			closed, err := store.transact(ctx, f.owner, p.request(action))
			if !errors.Is(err, errAssignmentRevision) || closed.status != "completed" || closed.state != nil ||
				closed.revision != p.out.revision+1 || closed.acceptedRevision != 0 {
				t.Fatalf("поздний ответ повлиял на завершение: %+v, %v", closed, err)
			}
			again, err := store.state(ctx, f.owner, f.id)
			if err != nil || again.revision != closed.revision || again.state != nil {
				t.Fatalf("повторное завершение при чтении: %v", err)
			}
			var data attemptData
			var valid bool
			end := start.Add(5 * time.Second)
			err = pool.QueryRow(ctx, `SELECT p.finished_at=$2 AND p.finish_reason=$3 AND p.last_activity_at=$4
				AND a.last_activity_at=$4 AND a.next_timeout_at IS NULL AND p.score=0 AND p.score_percent=0
				AND p.is_passed=$5 AND NOT p.is_diagnostic AND p.grade IS NULL
				AND (SELECT count(*)=$6::int+1 FROM test_assignment_commands WHERE assignment_id=a.id)
				AND (SELECT count(*)=$6 FROM test_answer_attempts e JOIN test_assignment_answers b
					ON e.assignment_answer_id=b.id WHERE b.attempt_id=p.id)
				AND (SELECT count(started_at)=1 AND count(answer)=$6 AND count(is_correct)=$6 AND count(score)=p.issued_count
					AND bool_and(score=0 AND time_expired=(position=1 AND $7::bool) AND answer_locked=time_expired)
					FROM test_assignment_answers WHERE attempt_id=p.id), p.data
				FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id WHERE p.id=$1`,
				f.attemptID, end, tc.reason, activity, last, eventCount, tc.question < seconds).Scan(&valid, &data)
			if err != nil || !valid || len(data.Sections) != 1 || data.Sections[0].FinishReason != tc.reason ||
				!data.Sections[0].FinishedAt.Equal(end) || len(data.Results) != len(s.Sections) {
				t.Fatalf("нарушен приоритет сроков или изменены ответы: %v, %+v", err, data)
			}
			if !last {
				part := data.Results[1]
				if part.SectionID != s.Sections[1].ID || part.Score != "0.0000" || part.MaxScore != "29.6295" ||
					part.ScorePercent != "0.00" || part.IsPassed != nil {
					t.Fatalf("не сохранён результат неоткрытого раздела: %+v", part)
				}
			}
		})
	}
}

func testStoredFinishRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	p := startAnswerSession(t, ctx, pool, s)
	cmd := p.request(finishStep(rightChoice))
	// К моменту записи команды закрыты и попытка, и назначение.
	if _, err := pool.Exec(ctx, `CREATE TRIGGER fail_finish BEFORE INSERT ON test_assignment_commands
		FOR EACH ROW WHEN (NEW.action='finish') EXECUTE FUNCTION testing_reject_change()`); err != nil {
		t.Fatal(err)
	}
	store := fixtureStore(pool, time.Second)
	out, err := store.transact(ctx, p.owner, cmd)
	if _, dropErr := pool.Exec(ctx, "DROP TRIGGER fail_finish ON test_assignment_commands"); dropErr != nil {
		t.Fatal(dropErr)
	}
	var dbErr *pgconn.PgError
	if out != nil || !errors.As(err, &dbErr) || dbErr.Code != "23514" {
		t.Fatalf("ожидался отказ записи команды: %v", err)
	}
	var intact bool
	err = pool.QueryRow(ctx, `SELECT a.revision=$2 AND a.status='in_progress' AND a.credited_attempt_id IS NULL
		AND p.revision=1 AND p.status='in_progress' AND p.finished_at IS NULL AND NOT (p.data ? 'results')
		AND (SELECT bool_and(revision=1 AND answer IS NULL AND score IS NULL) FROM test_assignment_answers WHERE attempt_id=p.id)
		AND NOT EXISTS (SELECT FROM test_answer_attempts e JOIN test_assignment_answers b
			ON e.assignment_answer_id=b.id WHERE b.attempt_id=p.id)
		FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id WHERE p.id=$1`,
		p.attemptID, p.out.revision).Scan(&intact)
	if err != nil || !intact {
		t.Fatalf("после отката сохранилась часть результата: %v", err)
	}
	p.finish(t, 2*time.Second, cmd)
}
