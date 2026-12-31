package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testAttemptConcurrency(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Run("FinishTimeout", func(t *testing.T) { testFinishTimeoutRace(t, ctx, pool) })
	t.Run("Start", func(t *testing.T) {
		f := seedAssignment(t, ctx, pool, storedSnapshot(t, 3), false)
		first := assignmentCommand{assignmentID: f.id, requestID: answerID1, expectedRevision: f.revision,
			attemptCommand: attemptCommand{action: startAttempt}}
		second := first
		second.requestID = answerID2
		winner := raceCommands(t, ctx, pool, f, first, second, errAssignmentRevision)
		checkAttemptRows(t, ctx, pool, `SELECT a.attempts_started=1 AND a.active_attempt_id=$2
			AND (SELECT count(*)=1 AND min(revision)=1 FROM test_assignment_attempts WHERE assignment_id=a.id)
			AND (SELECT count(*)=6 AND bool_and(revision=1 AND answer IS NULL AND attempts_used=0 AND score IS NULL)
				FROM test_assignment_answers WHERE assignment_id=a.id)
			AND NOT EXISTS (SELECT FROM test_answer_attempts e JOIN test_assignment_answers b
				ON b.id=e.assignment_answer_id WHERE b.assignment_id=a.id)
			FROM v_test_assignments a WHERE a.id=$1`, f.id, winner.out.attemptID)
	})
	for _, tc := range []struct {
		name   string
		action attemptAction
	}{
		{"NextAttempt", nextAttempt},
		{"NextVsFinalize", finalizeAssignment},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := startAnswerSession(t, ctx, pool, singleQuestionAssignment(t))
			p.out = p.finish(t, time.Second, p.request(finishStep(wrongChoice)))
			winner := raceCommands(t, ctx, pool, p.storedAssignmentFixture,
				p.between(nextAttempt, answerID2), p.between(tc.action, answerID3), errAssignmentRevision)
			next := winner.cmd.action == nextAttempt
			checkAttemptRows(t, ctx, pool, `SELECT a.credited_attempt_id=$2 AND a.attempts_started=1+$3::boolean::int
				AND (a.status='in_progress')=$3 AND (a.active_attempt_id IS NOT NULL)=$3
				AND CASE WHEN $3 THEN a.active_attempt_id::text=$4 AND a.score IS NULL ELSE a.score=0 END
				AND (SELECT count(*)=a.attempts_started AND bool_and(
					CASE p.attempt_number WHEN 1 THEN p.revision=2 AND p.score=0 AND b.revision=2 AND b.score=0
						WHEN 2 THEN p.revision=1 AND p.score IS NULL AND b.revision=1 AND b.answer IS NULL END)
					FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE p.assignment_id=a.id)
				AND (SELECT count(*)=1 AND bool_and(b.attempt_id=$2 AND e.answer=b.answer AND e.score=0)
					FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE b.assignment_id=a.id)
				FROM v_test_assignments a WHERE a.id=$1`, p.id, p.attemptID, next, winner.out.attemptID)
		})
	}
	for _, tc := range []struct {
		name                      string
		sameKey, sameAnswer, last bool
		wantErr                   error
	}{
		{"Duplicate", true, true, false, nil},
		{"KeyConflict", true, false, false, errAssignmentRequest},
		{"RevisionConflict", false, false, false, errAssignmentRevision},
		{"LastAnswer", false, false, true, errAssignmentRevision},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := startAnswerSession(t, ctx, pool, storedSnapshot(t, 3))
			used := int64(1)
			if tc.last {
				p.send(t, 1, answerStep(wrongChoice))
				used++
			}
			first, second := p.request(answerStep(wrongChoice)), p.request(answerStep(rightChoice))
			if tc.sameAnswer {
				second = first
			}
			if !tc.sameKey {
				second.requestID = answerID2
			}
			winner := raceCommands(t, ctx, pool, p.storedAssignmentFixture, first, second, tc.wantErr)
			correct := string(winner.cmd.answer) == rightChoice
			p.checkWrites(t, ctx, pool, used, used, used+1)
			checkAttemptRows(t, ctx, pool, `SELECT b.attempts_used=$2 AND b.answer_locked=($2=2 OR $3)
				AND b.is_correct=$3 AND b.score=CASE WHEN $3 THEN b.max_score ELSE 0 END
				AND lower(b.answer->>'option_id')=lower($4::jsonb->>'option_id')
				AND (SELECT count(*)=$2 AND bool_and(e.sequence_number=e.attempt_number AND e.event_type='submitted'
					AND CASE WHEN e.sequence_number=$2 THEN e.answer=b.answer AND e.score=b.score AND e.is_correct=b.is_correct
						ELSE e.sequence_number=1 AND NOT e.is_correct AND e.score=0 END)
					FROM test_answer_attempts e WHERE e.assignment_answer_id=b.id)
				FROM test_assignment_answers b WHERE b.attempt_id=$1 AND b.position=1`,
				p.attemptID, used, correct, winner.cmd.answer)
		})
	}
	t.Run("MoveFinish", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := startAnswerSession(t, ctx, pool, s)
		move, finish := p.request(moveStep(2, wrongChoice)), p.request(finishStep(rightChoice))
		finish.requestID = answerID2
		winner := raceCommands(t, ctx, pool, p.storedAssignmentFixture, move, finish, errAssignmentRevision)
		checkAttemptRows(t, ctx, pool, `SELECT p.revision=2 AND b.revision=2 AND b.is_correct=$2
			AND (SELECT count(*)=1 AND bool_and(e.answer=b.answer AND e.score=b.score)
				FROM test_answer_attempts e JOIN test_assignment_answers r ON r.id=e.assignment_answer_id WHERE r.attempt_id=p.id)
			AND CASE WHEN $2 THEN p.status='completed' AND a.score=p.score AND p.score=b.max_score AND b.score=p.score
				ELSE p.status='in_progress' AND p.current_position=2 AND p.score IS NULL AND b.score=0 END
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
			JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE p.id=$1 AND b.position=1`,
			p.attemptID, winner.cmd.action == finishAttempt)
	})
	t.Run("Rollback", func(t *testing.T) { testConcurrentRollback(t, ctx, pool) })
	t.Run("LostReceipt", func(t *testing.T) { testLostReceipt(t, ctx, pool) })
	t.Run("Invalidate", func(t *testing.T) { testInvalidationRace(t, ctx, pool) })
	t.Run("Independent", func(t *testing.T) { testIndependentAssignments(t, ctx, pool) })
}

func checkAttemptRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
		t.Fatalf("неверное состояние прохождения в PostgreSQL: %v, %v", args, err)
	}
}

const lockAssignmentRow = "SELECT FROM test_assignments WHERE id=$1 FOR UPDATE"

type commandResult struct {
	cmd assignmentCommand
	out *assignmentReceipt
	err error
}

// Оба соединения должны быть в очереди блокировки до снятия барьера.
// Порядок получения ответов не обязан совпадать с порядком COMMIT.
func queuedCommands(t *testing.T, ctx context.Context, pool *pgxpool.Pool, f storedAssignmentFixture, first, second assignmentCommand) []commandResult {
	t.Helper()
	store := fixtureStore(pool, 2*time.Second)
	call := func(cmd assignmentCommand) func(context.Context) commandResult {
		return func(ctx context.Context) commandResult {
			out, err := store.transact(ctx, f.owner, cmd)
			return commandResult{cmd, out, err}
		}
	}
	return blockedRequests(t, ctx, pool, lockAssignmentRow, []any{f.id}, call(first), call(second))
}

func raceCommands(t *testing.T, ctx context.Context, pool *pgxpool.Pool, f storedAssignmentFixture, first, second assignmentCommand, wantErr error) commandResult {
	t.Helper()
	results := queuedCommands(t, ctx, pool, f, first, second)
	winner, other := results[0], results[1]
	if winner.err != nil || winner.out == nil || winner.out.replayed {
		winner, other = other, winner
	}
	got := winner.out
	if winner.err != nil || got == nil || got.replayed || got.revision != first.expectedRevision+1 ||
		got.acceptedRevision != got.revision || !errors.Is(other.err, wantErr) {
		t.Fatalf("ожидалась одна запись и %v, получено %+v (%v), %+v (%v)", wantErr, got, winner.err, other.out, other.err)
	}
	expected := *got
	switch wantErr {
	case nil:
		expected.replayed = true
	case errAssignmentRevision:
		expected.acceptedAttemptID, expected.acceptedRevision = "", 0
	case errAssignmentRequest:
		if other.out != nil {
			t.Fatal("конфликт ключа раскрыл чужое подтверждение")
		}
	}
	if wantErr != errAssignmentRequest && !reflect.DeepEqual(other.out, &expected) {
		t.Fatalf("второй запрос не получил актуальное состояние: %+v, ожидалось %+v", other.out, expected)
	}
	checkAttemptRows(t, ctx, pool, `SELECT a.revision=$2 AND (SELECT count(*)=$2-1 AND
		count(*) FILTER (WHERE c.request_id=$3 AND c.action=$4 AND c.accepted_revision=$2
			AND coalesce(c.attempt_id::text,'')=$5)=1 FROM test_assignment_commands c WHERE c.assignment_id=a.id)
		FROM test_assignments a WHERE a.id=$1`, f.id, got.revision, winner.cmd.requestID, winner.cmd.action, got.acceptedAttemptID)
	return winner
}

// nextval не откатывается. Ошибка возникает только у первого запроса,
// когда часть варианта или текущий ответ уже записаны в его транзакции.
// Второй запрос с тем же ключом должен сам выполнить команду с нуля.
func testConcurrentRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name, table, failAt string
	}{
		{"FourthQuestion", "test_assignment_answers", "4"},
		{"AnswerHistory", "test_answer_attempts", "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := seedAssignment(t, ctx, pool, storedSnapshot(t, 3), false)
			cmd := assignmentCommand{assignmentID: f.id, requestID: answerID1, expectedRevision: f.revision,
				attemptCommand: attemptCommand{action: startAttempt}}
			answer := tc.table == "test_answer_attempts"
			if answer {
				out, err := fixtureStore(pool, 0).transact(ctx, f.owner, cmd)
				if err != nil {
					t.Fatal(err)
				}
				f.revision, f.attemptID, f.itemID = out.revision, out.attemptID, out.state.Question.ItemID
				cmd = f.command()
				cmd.requestID = answerID2
			}
			if _, err := pool.Exec(ctx, `CREATE SEQUENCE fail_once;
				CREATE TRIGGER fail_insert BEFORE INSERT ON `+tc.table+`
				FOR EACH ROW WHEN (nextval('fail_once')=`+tc.failAt+`) EXECUTE FUNCTION testing_reject_change()`); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := pool.Exec(ctx, "DROP TRIGGER fail_insert ON "+tc.table+"; DROP SEQUENCE fail_once"); err != nil {
					t.Error(err)
				}
			})
			results := queuedCommands(t, ctx, pool, f, cmd, cmd)
			ok, failed := results[0], results[1]
			if ok.err != nil {
				ok, failed = failed, ok
			}
			var dbErr *pgconn.PgError
			if failed.out != nil || !errors.As(failed.err, &dbErr) || dbErr.Code != "23514" ||
				ok.err != nil || ok.out == nil || ok.out.replayed || ok.out.acceptedRevision != f.revision+1 {
				t.Fatalf("ошибка отката или повторного запроса %s: %+v, %+v", cmd.action, failed, ok)
			}
			if answer {
				f.checkWrites(t, ctx, pool, 1, 1, 2)
			} else {
				f.revision++
				f.checkWrites(t, ctx, pool, 0, 0, 1)
			}
			checkAttemptRows(t, ctx, pool, `SELECT count(*)=6 AND count(DISTINCT attempt_id)=1
				AND bool_and(attempt_id=$2) AND count(answer)=$3::boolean::int AND sum(attempts_used)=$3::boolean::int
				AND count(score)=$3::boolean::int AND coalesce(sum(score),0)=0
				FROM test_assignment_answers WHERE assignment_id=$1`, f.id, ok.out.attemptID, answer)
		})
	}
}

// Первый ответ отбрасываем после COMMIT. Повтор с другого соединения должен
// восстановить подтверждение, а state — тот же прогресс без подтверждения.
func testLostReceipt(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 3)
	s.Sections = s.Sections[:1]
	s.Test.Data.Attempts.AllowAfterPass = true
	p := answerSession{ctx: ctx, pool: pool, storedAssignmentFixture: seedAssignment(t, ctx, pool, s, false)}
	p.out = &assignmentReceipt{revision: p.revision}
	reconnected, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	var previous assignmentCommand
	for i, step := range []attemptCommand{
		{action: startAttempt}, answerStep(rightChoice), moveStep(2, "null"), finishStep("null"),
		{action: nextAttempt}, finishStep("null"), {action: finalizeAssignment},
	} {
		elapsed := time.Duration(i) * time.Second
		var cmd assignmentCommand
		switch step.action {
		case startAttempt:
			cmd = p.between(step.action, answerID1)
		case nextAttempt:
			cmd = p.between(step.action, answerID2)
		case finalizeAssignment:
			cmd = p.between(step.action, answerID3)
		default:
			cmd = p.request(step)
		}
		if _, err := fixtureStore(pool, elapsed).transact(ctx, p.owner, cmd); err != nil {
			t.Fatalf("первый запрос %s: %v", step.action, err)
		}
		before := previewDatabaseState(t, ctx, pool)
		store := fixtureStore(reconnected, elapsed)
		got, err := store.transact(ctx, p.owner, cmd)
		if err != nil || !got.replayed || got.revision != cmd.expectedRevision+1 || got.acceptedRevision != got.revision {
			t.Fatalf("потеря подтверждения %s: %+v, %v", step.action, got, err)
		}
		wantID := cmd.attemptID
		if step.action == startAttempt || step.action == nextAttempt {
			wantID = got.attemptID
			if wantID == "" || wantID == p.attemptID {
				t.Fatal("не восстановлен UUID нового запуска")
			}
			p.attemptID = wantID
		}
		if got.acceptedAttemptID != wantID {
			t.Fatalf("подтверждение %s относится к другой попытке", step.action)
		}
		changed := cmd
		changed.expectedRevision++
		if _, err := store.transact(ctx, p.owner, changed); !errors.Is(err, errAssignmentRequest) {
			t.Fatalf("повтор %s с другой редакцией: %v", step.action, err)
		}
		if step.action == submitAnswer {
			previous = cmd
		}
		if step.action == nextAttempt {
			old, err := store.transact(ctx, p.owner, previous)
			if err != nil || !old.replayed || old.acceptedAttemptID != previous.attemptID ||
				old.acceptedRevision != previous.expectedRevision+1 || old.revision != got.revision ||
				old.attemptID != got.attemptID || !reflect.DeepEqual(old.state, got.state) || old.state.Answer != nil {
				t.Fatalf("повтор из первой попытки затронул вторую: %+v, %v", old, err)
			}
			previous.expectedRevision, previous.requestID = got.revision, answerID3
			if _, err := store.transact(ctx, p.owner, previous); !errors.Is(err, errAttemptClosed) {
				t.Fatalf("команда первой попытки с новой редакцией: %v", err)
			}
		}
		got.replayed = false
		p.out = got
		p.checkState(t)
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatalf("повтор %s изменил данные", step.action)
		}
	}
	checkAttemptRows(t, ctx, pool, `SELECT a.revision=8 AND a.attempts_started=2 AND a.credited_attempt_number=1
		AND a.score=99999999.9999 AND (SELECT count(*)=7 FROM test_assignment_commands WHERE assignment_id=a.id)
		AND (SELECT count(*)=6 AND sum(attempts_used)=1 FROM test_assignment_answers WHERE assignment_id=a.id)
		AND (SELECT count(*)=1 AND bool_and(e.score=a.score AND e.answer=b.answer AND b.attempt_id=a.credited_attempt_id)
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE b.assignment_id=a.id)
		FROM v_test_results a WHERE a.id=$1`, p.id)
}

func testInvalidationRace(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := startAnswerSession(t, ctx, pool, singleQuestionAssignment(t))
	p.out = p.finish(t, time.Second, p.request(finishStep(rightChoice)))
	checkAttemptRows(t, ctx, pool, "SELECT count(*)=1 FROM v_test_results WHERE id=$1", p.id)
	before := preservedOnInvalidate(t, ctx, pool, p.id)
	invalidate := func(reason string) func(context.Context) error {
		return func(ctx context.Context) error {
			return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE test_assignments SET invalidated_at=clock_timestamp(),
					invalidated_by=(SELECT id FROM accounts WHERE login='attempts'), invalidation_reason=$2
					WHERE id=$1`, p.id, reason); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,
					idempotency_key,request_hash,assignment_id,accepted_revision,created_count,data)
					SELECT 'invalidate',u.id,u.login,gen_random_uuid(),sha256('invalidate'),a.id,a.revision,0,
						jsonb_build_object('schema_version',1,'reason',a.invalidation_reason)
					FROM test_assignments a JOIN accounts u ON u.id=a.invalidated_by WHERE a.id=$1`, p.id)
				return err
			})
		}
	}
	results := blockedRequests(t, ctx, pool, lockAssignmentRow, []any{p.id}, invalidate("Ошибка"), invalidate("Дубликат"))
	if results[0] != nil {
		results[0], results[1] = results[1], results[0]
	}
	var dbErr *pgconn.PgError
	if results[0] != nil || !errors.As(results[1], &dbErr) || dbErr.Code != "23514" {
		t.Fatalf("ожидалось одно аннулирование: %v", results)
	}
	if preservedOnInvalidate(t, ctx, pool, p.id) != before {
		t.Fatal("конкурентное аннулирование изменило итог или историю прохождения")
	}
	checkAttemptRows(t, ctx, pool, `SELECT a.revision=$2 AND a.invalidated_at IS NOT NULL AND a.score=b.max_score
		AND NOT EXISTS (SELECT FROM v_test_results WHERE id=a.id)
		AND (SELECT count(*)=1 AND bool_and(accepted_revision=a.revision AND actor_account_id=a.invalidated_by
			AND data->>'reason'=a.invalidation_reason) FROM test_assignment_operations
			WHERE assignment_id=a.id AND action='invalidate')
		AND p.revision=2 AND b.revision=2 AND p.score=a.score AND b.score=a.score
		AND (SELECT count(*)=1 AND bool_and(score=b.score AND answer=b.answer) FROM test_answer_attempts WHERE assignment_answer_id=b.id)
		AND (SELECT count(*)=2 FROM test_assignment_commands WHERE assignment_id=a.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=$1`, p.id, p.out.revision+1)
}

func testIndependentAssignments(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := startAnswerSession(t, ctx, pool, storedSnapshot(t, 3))
	other := p.startTimeoutPeer(t)
	cmd := p.request(answerStep(rightChoice))
	peer := cmd
	peer.assignmentID = other
	if err := pool.QueryRow(ctx, "SELECT id::text FROM test_assignment_attempts WHERE assignment_id=$1", other).Scan(&peer.attemptID); err != nil {
		t.Fatal(err)
	}
	// Вызов часов идёт под всеми блокировками первого назначения. Второе
	// должно успеть зафиксироваться даже у того же сотрудника с тем же ключом.
	store := pgAttemptStore{pool: pool, now: func() time.Time {
		limited, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		out, err := fixtureStore(pool, 2*time.Second).transact(limited, p.owner, peer)
		if err != nil || out.replayed || out.acceptedAttemptID != peer.attemptID {
			t.Fatalf("независимое назначение заблокировано: %v", err)
		}
		return attemptStartTime.Add(2 * time.Second)
	}}
	if out, err := store.transact(ctx, p.owner, cmd); err != nil || out.replayed || out.acceptedAttemptID != p.attemptID {
		t.Fatalf("не сохранён первый ответ: %v", err)
	}
	for _, id := range []string{p.id, other} {
		f := p.storedAssignmentFixture
		f.id = id
		f.checkWrites(t, ctx, pool, 1, 1, 2)
		checkAttemptRows(t, ctx, pool, `SELECT b.score=b.max_score AND e.score=b.score AND e.answer=b.answer AND b.attempts_used=1
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE b.assignment_id=$1`, id)
	}
}

func testFinishTimeoutRace(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name, reason string
		elapsed      time.Duration
		wantErr      error
		events       int
	}{
		{"Before", "submitted", time.Second - time.Microsecond, nil, 1},
		{"AtDeadline", "timeout", time.Second, errAssignmentRevision, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			limit := 1
			s.Test.TimeLimitSeconds, s.Test.Data.Attempts.Limit = &limit, 1
			p := startAnswerSession(t, ctx, pool, s)
			// Фоновый обработчик уже видит срок, но finish удерживает строку.
			// После COMMIT повторная выборка не должна завершить её ещё раз.
			deadline := attemptStartTime.Add(time.Second)
			worker := fixtureStore(pool, time.Second)
			skipLocked := func() {
				t.Helper()
				id, err := worker.processTimeout(ctx, activeTimeout, &deadline, []string{})
				if err != nil || id != "" {
					t.Fatalf("повторная обработка попытки: %s, %v", id, err)
				}
			}
			store := pgAttemptStore{pool: pool, now: func() time.Time {
				skipLocked()
				return attemptStartTime.Add(tc.elapsed)
			}}
			out, err := store.transact(ctx, p.owner, p.request(finishStep(rightChoice)))
			if !errors.Is(err, tc.wantErr) || out.status != "completed" || out.revision != p.revision+1 ||
				(out.acceptedRevision != 0) != (tc.wantErr == nil) {
				t.Fatalf("завершение на границе: %+v, %v", out, err)
			}
			skipLocked()
			checkAttemptRows(t, ctx, pool, `SELECT a.revision=$2 AND p.revision=2 AND a.finish_reason=$3
				AND p.finish_reason=$3 AND a.finished_at=$4 AND p.finished_at=$4 AND a.score=p.score AND p.score=b.score
				AND b.score=CASE WHEN $5::int=1 THEN b.max_score ELSE 0 END AND (b.answer IS NOT NULL)=($5=1)
				AND (SELECT count(*)=$5 FROM test_answer_attempts WHERE assignment_answer_id=b.id)
				AND (SELECT count(*)=1+$5 FROM test_assignment_commands WHERE assignment_id=a.id)
				FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
				JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=$1`,
				p.id, out.revision, tc.reason, attemptStartTime.Add(tc.elapsed), tc.events)
		})
	}
}
