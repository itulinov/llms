package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresAttempts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	if _, err := pool.Exec(ctx, `INSERT INTO accounts (login,password_hash,role) VALUES ('attempts','test','admin')`); err != nil {
		t.Fatal(err)
	}
	// Фоновая выборка охватывает всю БД. Проверяем её до создания
	// незавершённых попыток остальных сценариев с моделируемыми часами.
	t.Run("Timeouts", func(t *testing.T) { testAssignmentTimeouts(t, ctx, pool) })
	t.Run("README", func(t *testing.T) { testAssignmentREADME(t, ctx, pool) })
	t.Run("Concurrency", func(t *testing.T) { testAttemptConcurrency(t, ctx, pool) })
	t.Run("Locks", func(t *testing.T) { testAssignmentLocks(t, ctx, pool) })
	t.Run("Commands", func(t *testing.T) { testAssignmentCommands(t, ctx, pool) })
	t.Run("Rollback", func(t *testing.T) { testAssignmentRollback(t, ctx, pool) })
	t.Run("ReplayAfterTimeout", func(t *testing.T) { testReplayAfterTimeout(t, ctx, pool) })
	t.Run("Time", func(t *testing.T) { testAssignmentTime(t, ctx, pool) })
	t.Run("Publication", func(t *testing.T) { testAssignmentPublication(t, ctx, pool) })
	t.Run("Start", func(t *testing.T) { testFirstStart(t, ctx, pool) })
	t.Run("StartExpired", func(t *testing.T) { testStartExpired(t, ctx, pool) })
	t.Run("ResultValidity", func(t *testing.T) { testStartValidity(t, ctx, pool) })
	t.Run("StartRollback", func(t *testing.T) { testStartRollback(t, ctx, pool) })
	t.Run("Resume", func(t *testing.T) { testResume(t, ctx, pool) })
	t.Run("ResumeTimers", func(t *testing.T) { testResumeTimers(t, ctx, pool) })
	t.Run("ExpiredBeforeStart", func(t *testing.T) { testExpiredBeforeStart(t, ctx, pool) })
	t.Run("AnswerTypes", func(t *testing.T) { testStoredAnswerTypes(t, ctx, pool) })
	t.Run("AnswerEdits", func(t *testing.T) { testStoredAnswerEdits(t, ctx, pool) })
	t.Run("AnswerMoveRollback", func(t *testing.T) { testStoredMoveRollback(t, ctx, pool) })
	t.Run("AnswerNavigation", func(t *testing.T) { testStoredAnswerNavigation(t, ctx, pool) })
	t.Run("AnswerTimers", func(t *testing.T) { testStoredAnswerTimers(t, ctx, pool) })
	t.Run("AnswerExpiredSkip", func(t *testing.T) { testStoredExpiredSkip(t, ctx, pool) })
	t.Run("Finish", func(t *testing.T) { testStoredFinish(t, ctx, pool) })
	t.Run("FinishNull", func(t *testing.T) { testStoredFinishNull(t, ctx, pool) })
	t.Run("FinishResults", func(t *testing.T) { testStoredFinishResults(t, ctx, pool) })
	t.Run("FinishTimers", func(t *testing.T) { testStoredFinishTimers(t, ctx, pool) })
	t.Run("FinishRollback", func(t *testing.T) { testStoredFinishRollback(t, ctx, pool) })
	t.Run("Series", func(t *testing.T) { testStoredSeries(t, ctx, pool) })
	t.Run("PassPriority", func(t *testing.T) { testStoredPassPriority(t, ctx, pool) })
	t.Run("RepeatWindow", func(t *testing.T) { testRepeatWindow(t, ctx, pool) })
	t.Run("ExtendedDeadlines", func(t *testing.T) { testExtendedDeadlines(t, ctx, pool) })
	t.Run("RepeatSelection", func(t *testing.T) { testRepeatSelection(t, ctx, pool) })
	t.Run("Finalize", func(t *testing.T) { testStoredFinalize(t, ctx, pool) })
}

func testAssignmentREADME(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	examples := readmeTestExamples(t, "test-attempt", "active", "history", "result")
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(readme), "\r\n", "\n")
	f := seedAssignment(t, ctx, pool, readmeExtendedPublication(t).snapshot, false)
	checkQuery := func(name string) {
		t.Helper()
		header := "```sql test-attempt " + name + "\n"
		_, block, _ := strings.Cut(doc, header)
		query, _, ok := strings.Cut(block, ";\n```")
		if !ok || strings.Count(doc, header) != 1 {
			t.Fatalf("в README нужен один SQL-запрос test-attempt %s", name)
		}
		tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, "SET LOCAL TIME ZONE 'UTC'"); err != nil {
			t.Fatal(err)
		}
		var got json.RawMessage
		if err := tx.QueryRow(ctx, "SELECT jsonb_agg(q) FROM ("+query+") q", f.id).Scan(&got); err != nil {
			t.Fatalf("SQL %s: %v", name, err)
		}
		want := string(examples[name])
		if name != "history" {
			want = "[" + want + "]"
		}
		checkBuilderJSON(t, got, want)
	}

	// Повторяем действия из предпросмотра по времени его ответов.
	// В постоянном прохождении вместо advance_wait читаем state через минуту.
	var steps []struct{ Request, Response json.RawMessage }
	raw := readmeTestExamples(t, "test-preview", "sequence")["sequence"]
	if err := json.Unmarshal(raw, &steps); err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		in, problem := readPreviewRequest(publishRequest(previewPath, string(step.Request)))
		if problem != nil {
			t.Fatal(problem)
		}
		var want previewOutput
		if err := json.Unmarshal(step.Response, &want); err != nil {
			t.Fatal(err)
		}
		store := fixtureStore(pool, want.ServerTime.Sub(attemptStartTime))
		cmd := assignmentCommand{assignmentID: f.id, expectedRevision: f.revision,
			requestID: creationID("readme", f.id, string(step.Request)).String(), attemptID: f.attemptID,
			attemptCommand: attemptCommand{action: attemptAction(in.action), itemID: in.itemID, answer: in.answer}}
		if in.action == "advance_wait" {
			cmd = assignmentCommand{assignmentID: f.id, attemptCommand: attemptCommand{action: readAttempt}}
		}
		out, err := store.transact(ctx, f.owner, cmd)
		if err != nil {
			t.Fatalf("команда %s: %v", cmd.action, err)
		}
		f.revision, f.attemptID = out.revision, out.attemptID
		checkBuilderJSON(t, previewResponse{
			PreviewID: want.PreviewID, StateVersion: want.StateVersion, ServerTime: out.serverTime,
			TestDeadline: out.testDeadline, SectionDeadline: out.sectionDeadline, QuestionDeadline: out.questionDeadline,
			Assignment: out.assignment, State: out.state, Result: out.result, CreditedResult: out.creditedResult,
		}, string(step.Response))
		if cmd.action == startAttempt {
			checkQuery("active")
		}
	}
	checkQuery("history")
	checkQuery("result")
}

// Сравниваем JSONB из одного снимка БД без преобразования дробных баллов
// и времени в клиентские типы. Порядок строк от плана запроса не зависит.
const assignmentHistorySQL = `
		(SELECT jsonb_agg(a ORDER BY id) FROM test_assignments a),
		(SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p),
		(SELECT jsonb_agg(r ORDER BY id) FROM test_assignment_answers r),
		(SELECT jsonb_agg(e ORDER BY id) FROM test_answer_attempts e),
		(SELECT jsonb_agg(c ORDER BY assignment_id, request_id) FROM test_assignment_commands c),
		(SELECT jsonb_agg(a ORDER BY id) FROM v_test_assignments a),
		(SELECT jsonb_agg(p ORDER BY id) FROM v_test_assignment_attempts p),
		(SELECT jsonb_agg(s ORDER BY id) FROM v_test_results s),
		(SELECT jsonb_agg(q ORDER BY question_id, question_revision) FROM v_test_question_statistics q)`

func publishedHistory(t *testing.T, ctx context.Context, pool *pgxpool.Pool, version testPublication) string {
	t.Helper()
	var state string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(v, `+assignmentHistorySQL+`
		)::text FROM test_versions v WHERE v.id=$1`, version.ID).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func startPublishedSession(t *testing.T, ctx context.Context, pool *pgxpool.Pool, version testPublication) *answerSession {
	t.Helper()
	var f storedAssignmentFixture
	err := pool.QueryRow(ctx, `WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Ученик') RETURNING id)
		INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
		SELECT $1,$2,id,'manual','manual',gen_random_uuid()::text FROM person
		RETURNING id::text, collaborator_id::text, revision`, version.TestID, version.ID).Scan(&f.id, &f.owner, &f.revision)
	if err != nil {
		t.Fatal(err)
	}
	out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.state == nil {
		t.Fatalf("запуск по публикации %s: %v", version.ID, err)
	}
	f.revision, f.attemptID, f.itemID = out.revision, out.attemptID, out.state.Question.ItemID
	return &answerSession{ctx, pool, f, out}
}

type storedAssignmentFixture struct {
	owner, id, attemptID, itemID string
	revision                     int64
}

// Создаём уже начатое прохождение напрямую. В текущем банке и конструкторе
// нет ни одного из выданных вопросов, всё содержимое есть только в публикации.
func seedAssignment(t *testing.T, ctx context.Context, pool *pgxpool.Pool, s *testSnapshot, active bool) storedAssignmentFixture {
	t.Helper()
	var f storedAssignmentFixture
	start := attemptStartTime
	s.Test.ID = creationID("test", t.Name(), "attempt").String()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "INSERT INTO collaborators(lastname) VALUES ('Участник') RETURNING id::text").Scan(&f.owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO tests (id,name) VALUES ($1,'Текущий тест')", s.Test.ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `WITH publication AS (
			INSERT INTO test_versions (test_id, version, source_revision, published_by, published_by_login, data)
			SELECT $1, 1, $2, id, login, $3 FROM accounts WHERE login='attempts' RETURNING test_id, id
		) INSERT INTO test_assignments (test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
			SELECT test_id, id, $4, 'manual','manual',gen_random_uuid()::text FROM publication
			RETURNING id::text,revision`, s.Test.ID, s.Test.Revision, builderJSON(t, s), f.owner).
			Scan(&f.id, &f.revision); err != nil || !active {
			return err
		}
		v, _ := storedVariant(t, s)
		a := newTestAttempt(v, start, s.Test.TimeLimitSeconds, nil)
		a.issueQuestion(start)
		next, err := a.nextTimeout()
		if err != nil {
			return err
		}
		r, err := a.record(start, false)
		if err != nil {
			return err
		}
		f.itemID = r.questions[0].itemID
		if err := tx.QueryRow(ctx, `UPDATE test_assignments SET status='in_progress', attempts_started=1,
			started_at=$2, last_activity_at=$2, expires_at=$3, next_timeout_at=$4 WHERE id=$1 RETURNING revision`,
			f.id, start, r.expiresAt, next).Scan(&f.revision); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO test_assignment_attempts (assignment_id, attempt_number, started_at,
			last_activity_at, expires_at, issued_count, current_section_id, current_position, section_started_at, section_deadline, data)
			VALUES ($1,1,$2,$2,$3,$4,$5,1,$2,$6,$7) RETURNING id::text`, f.id, start, r.expiresAt,
			r.issuedCount, r.currentSectionID, r.sectionDeadline, r.data).Scan(&f.attemptID); err != nil {
			return err
		}
		var batch pgx.Batch
		for _, q := range r.questions {
			batch.Queue(`INSERT INTO test_assignment_answers (assignment_id,attempt_id,question_id,question_revision,
				section_id,item_id,position,section_position,max_score,max_answer_attempts,data,started_at,question_deadline)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::bigint/10000::numeric,$10,$11,$12,$13)`,
				f.id, f.attemptID, q.questionID, q.questionRevision, q.sectionID, q.itemID, q.position, q.sectionPosition,
				q.maxScore, q.maxAttempts, q.data, q.startedAt, q.deadline)
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f storedAssignmentFixture) command() assignmentCommand {
	return assignmentCommand{assignmentID: f.id, requestID: answerID1, attemptID: f.attemptID,
		expectedRevision: f.revision, attemptCommand: attemptCommand{action: submitAnswer, itemID: f.itemID, answer: []byte(wrongChoice)}}
}

func fixtureStore(pool *pgxpool.Pool, elapsed time.Duration) pgAttemptStore {
	return pgAttemptStore{pool: pool, now: func() time.Time { return attemptStartTime.Add(elapsed) }}
}

// В этих сценариях меняется только ответ на первый вопрос.
func (f storedAssignmentFixture) checkWrites(t *testing.T, ctx context.Context, pool *pgxpool.Pool, changes, events, commands int64) {
	t.Helper()
	var root, attempt, answer, others, history, journal int64
	err := pool.QueryRow(ctx, `SELECT a.revision, p.revision, b.revision,
		(SELECT count(*) FROM test_assignment_answers WHERE attempt_id=p.id AND position>1 AND revision=1),
		(SELECT count(*) FROM test_answer_attempts WHERE assignment_answer_id=b.id),
		(SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=$1 AND b.position=1`, f.id).
		Scan(&root, &attempt, &answer, &others, &history, &journal)
	if err != nil || root != f.revision+changes || attempt != 1+changes || answer != 1+changes ||
		others != 5 || history != events || journal != commands {
		t.Fatalf("редакции %d/%d/%d, нетронутых вопросов %d, событий %d, команд %d: %v",
			root, attempt, answer, others, history, journal, err)
	}
}

func testAssignmentCommands(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 3)
	f := seedAssignment(t, ctx, pool, s, true)
	store := fixtureStore(pool, time.Second+789*time.Nanosecond)
	cmd := f.command()
	initial, err := store.state(ctx, f.owner, f.id)
	if err != nil || initial.state == nil || initial.state.Name != s.Test.Name || initial.state.Question.ItemID != f.itemID ||
		initial.state.Answer != nil || initial.revision != f.revision || initial.acceptedRevision != 0 {
		t.Fatalf("не загрузилось исходное состояние: %v", err)
	}
	f.checkWrites(t, ctx, pool, 0, 0, 0)
	first, err := store.transact(ctx, f.owner, cmd)
	if err != nil || first.replayed || first.acceptedRevision != f.revision+1 || first.revision != first.acceptedRevision ||
		first.acceptedAttemptID != f.attemptID || first.state.Answer.OptionID != answerID2 || *first.state.AttemptsUsed != 1 ||
		first.serverTime != attemptStartTime.Add(time.Second) {
		t.Fatalf("команда не подтверждена: %+v, %v", first, err)
	}
	f.checkWrites(t, ctx, pool, 1, 1, 1)
	for _, owner := range []string{answerID1, ""} {
		if out, err := store.transact(ctx, owner, cmd); !errors.Is(err, errAssignmentNotFound) || out != nil {
			t.Fatalf("чужому сотруднику доступно подтверждение: %v", err)
		}
	}
	bad := cmd
	bad.answer = []byte(rightChoice)
	if out, err := store.transact(ctx, f.owner, bad); !errors.Is(err, errAssignmentRequest) || out != nil {
		t.Fatalf("принят ключ с другим ответом: %v", err)
	}
	bad = cmd
	bad.expectedRevision++
	if _, err := store.transact(ctx, f.owner, bad); !errors.Is(err, errAssignmentRequest) {
		t.Fatalf("принят ключ с другой редакцией: %v", err)
	}
	bad.requestID, bad.attemptID = answerID2, answerID3
	if _, err := store.transact(ctx, f.owner, bad); !errors.Is(err, errAttemptClosed) {
		t.Fatalf("принят UUID другой попытки: %v", err)
	}
	bad = cmd
	bad.requestID = answerID2
	if out, err := store.transact(ctx, f.owner, bad); !errors.Is(err, errAssignmentRevision) ||
		out.revision != first.revision || out.acceptedRevision != 0 {
		t.Fatalf("принята устаревшая редакция: %v", err)
	}
	f.checkWrites(t, ctx, pool, 1, 1, 1)
	second := bad
	second.answer, second.expectedRevision = []byte(rightChoice), first.revision
	current, err := fixtureStore(pool, 2*time.Second).transact(ctx, f.owner, second)
	if err != nil || current.revision != first.revision+1 || *current.state.AttemptsUsed != 2 || !*current.state.AnswerLocked {
		t.Fatalf("вторая команда не принята: %v", err)
	}
	cmd.answer = []byte("  " + wrongChoice + "\n")
	again, err := fixtureStore(pool, 3*time.Second).transact(ctx, f.owner, cmd)
	if err != nil || !again.replayed || again.acceptedRevision != first.revision || again.acceptedAttemptID != f.attemptID ||
		again.revision != current.revision || !reflect.DeepEqual(again.state, current.state) {
		t.Fatalf("повтор не вернул прежнее подтверждение и текущее состояние: %v", err)
	}
	f.checkWrites(t, ctx, pool, 2, 2, 2)
	var valid bool
	err = pool.QueryRow(ctx, `SELECT bool_and(e.event_type='submitted' AND e.sequence_number=e.attempt_number AND
		e.score=CASE e.attempt_number WHEN 1 THEN 0 ELSE 99999999.9999 END AND
		e.is_correct=(e.attempt_number=2) AND e.answer->>'schema_version'='1'
		AND c.accepted_revision=$2::bigint+e.attempt_number AND c.attempt_id=b.attempt_id)
		FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
		JOIN test_assignment_commands c ON c.assignment_id=b.assignment_id AND
			c.request_id=CASE e.attempt_number WHEN 1 THEN $3::uuid ELSE $4::uuid END
		WHERE b.attempt_id=$1 AND b.position=1`, f.attemptID, f.revision, cmd.requestID, second.requestID).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("история не согласована с журналом команд: %v", err)
	}
}

func testAssignmentRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := seedAssignment(t, ctx, pool, storedSnapshot(t, 3), true)
	store, cmd := fixtureStore(pool, time.Second), f.command()
	invalid := cmd
	invalid.itemID = answerID3
	var problem *testError
	if out, err := store.transact(ctx, f.owner, invalid); out != nil ||
		!errors.As(err, &problem) || problem.Field != "item_id" {
		t.Fatalf("неверная ошибка при отклонении действия: %v", err)
	}
	f.checkWrites(t, ctx, pool, 0, 0, 0)
	// Обычная ошибка после обновления ответа и отложенная при COMMIT
	// должны одинаково откатывать всю команду, включая её ключ.
	for _, tc := range []struct{ create, table string }{
		{"CREATE TRIGGER fail_write BEFORE INSERT ON test_answer_attempts", "test_answer_attempts"},
		{"CREATE CONSTRAINT TRIGGER fail_write AFTER INSERT ON test_assignment_commands DEFERRABLE INITIALLY DEFERRED", "test_assignment_commands"},
	} {
		if _, err := pool.Exec(ctx, tc.create+" FOR EACH ROW EXECUTE FUNCTION testing_reject_change()"); err != nil {
			t.Fatal(err)
		}
		out, err := store.transact(ctx, f.owner, cmd)
		if _, dropErr := pool.Exec(ctx, "DROP TRIGGER fail_write ON "+tc.table); dropErr != nil {
			t.Fatal(dropErr)
		}
		var dbErr *pgconn.PgError
		if out != nil || !errors.As(err, &dbErr) || dbErr.Code != "23514" || !strings.Contains(dbErr.Message, tc.table) {
			t.Fatalf("нет ожидаемой ошибки записи %s: %v", tc.table, err)
		}
		f.checkWrites(t, ctx, pool, 0, 0, 0)
	}
	if out, err := store.transact(ctx, f.owner, cmd); err != nil || out.replayed {
		t.Fatalf("после отката нельзя повторить команду: %v", err)
	}
	f.checkWrites(t, ctx, pool, 1, 1, 1)
}

func testAssignmentTime(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	seconds := 5
	s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	f := seedAssignment(t, ctx, pool, s, true)
	checkTimeoutRows(t, ctx, pool, "SELECT next_timeout_at=$2 FROM test_assignments WHERE id=$1",
		f.id, attemptStartTime.Add(5*time.Second))
	store := fixtureStore(pool, 5*time.Second)
	cmd := f.command()
	cmd.action, cmd.position = moveQuestion, 2
	out, err := store.transact(ctx, f.owner, cmd)
	if !errors.Is(err, errAssignmentRevision) || out.revision != f.revision+1 || out.acceptedRevision != 0 ||
		out.state.Answer != nil || !*out.state.TimeExpired || !*out.state.AnswerLocked {
		t.Fatalf("серверный переход утрачен при отказе: %v", err)
	}
	current, err := store.state(ctx, f.owner, f.id)
	if err != nil || !reflect.DeepEqual(out, current) {
		t.Fatalf("изменённое состояние не сохранилось: %v", err)
	}
	f.checkWrites(t, ctx, pool, 1, 0, 0)
}

func testAssignmentPublication(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 1)
	f := seedAssignment(t, ctx, pool, s, false)
	store := pgAttemptStore{pool: pool}
	var dbTime time.Time
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&dbTime); err != nil {
		t.Fatal(err)
	}
	out, err := store.state(ctx, f.owner, f.id)
	if err != nil || out.status != "assigned" || out.revision != f.revision || out.serverTime.Before(dbTime) ||
		out.serverTime.Location() != time.UTC || out.state != nil {
		t.Fatalf("не удалось прочитать назначение до запуска: %v", err)
	}
	// Закрепляем другое назначение за публикацией с неверной редакцией.
	var badID string
	err = pool.QueryRow(ctx, `WITH broken AS (
		INSERT INTO test_versions (test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,2,source_revision+1,published_by,published_by_login,data FROM test_versions WHERE test_id=$1
		RETURNING test_id,id
	) INSERT INTO test_assignments (test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
	SELECT test_id,id,$2,'manual','manual',gen_random_uuid()::text FROM broken RETURNING id::text`,
		s.Test.ID, f.owner).Scan(&badID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.state(ctx, f.owner, f.id); err != nil {
		t.Fatalf("новая публикация помешала чтению закреплённой: %v", err)
	}
	if _, err := store.state(ctx, answerID2, badID); !errors.Is(err, errAssignmentNotFound) {
		t.Fatalf("до проверки владельца прочитан повреждённый снимок: %v", err)
	}
	var problem *testError
	if out, err := store.state(ctx, f.owner, badID); out != nil ||
		!errors.As(err, &problem) || problem.Code != "test_snapshot_invalid" {
		t.Fatalf("не проверена редакция снимка: %v", err)
	}
}

func testReplayAfterTimeout(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	seconds := 5
	settings := &s.Sections[0].Items[0].Question.Data.Settings
	settings.MaxAttempts, settings.TimeLimitSeconds = 2, &seconds
	f := seedAssignment(t, ctx, pool, s, true)
	checkTimeoutRows(t, ctx, pool, "SELECT next_timeout_at=$2 FROM test_assignments WHERE id=$1",
		f.id, attemptStartTime.Add(5*time.Second))
	cmd := f.command()
	first, err := fixtureStore(pool, time.Second).transact(ctx, f.owner, cmd)
	if err != nil || *first.state.AnswerLocked {
		t.Fatalf("ошибка первой команды: %v", err)
	}
	// Даже при потере подтверждения ответ расходуется один раз. Истечение
	// времени между запросами обновляет редакцию, но не создаёт событие ответа.
	for i := 0; i < 2; i++ {
		out, err := fixtureStore(pool, 6*time.Second).transact(ctx, f.owner, cmd)
		if err != nil || !out.replayed || out.acceptedRevision != first.revision || out.revision != first.revision+1 ||
			!*out.state.AnswerLocked || !*out.state.TimeExpired || *out.state.AttemptsUsed != 1 ||
			!reflect.DeepEqual(out.state.Answer, first.state.Answer) {
			t.Fatalf("повтор после истечения времени изменил ответ: %v", err)
		}
		f.checkWrites(t, ctx, pool, 2, 1, 1)
	}
}

func testAssignmentLocks(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := seedAssignment(t, ctx, pool, storedSnapshot(t, 1), true)
	other, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(ctx)
	// К моменту получения серверного времени все три уровня уже должны
	// быть заблокированы. NOWAIT позволяет проверить это без ожидания.
	store := pgAttemptStore{pool: pool, now: func() time.Time {
		for _, query := range []string{
			"SELECT FROM test_assignments WHERE id=$1",
			"SELECT FROM test_assignment_attempts WHERE assignment_id=$1",
			"SELECT FROM test_assignment_answers WHERE assignment_id=$1 AND position=1",
			"SELECT FROM test_assignment_answers WHERE assignment_id=$1 AND position=6",
		} {
			_, err := other.Exec(ctx, query+" FOR UPDATE NOWAIT", f.id)
			var dbErr *pgconn.PgError
			if !errors.As(err, &dbErr) || dbErr.Code != "55P03" {
				t.Fatalf("отсутствует блокировка %s: %v", query, err)
			}
		}
		return attemptStartTime
	}}
	if _, err := store.state(ctx, f.owner, f.id); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, "SELECT FROM test_assignments WHERE id=$1 FOR UPDATE NOWAIT", f.id); err != nil {
		t.Fatalf("после чтения осталась блокировка: %v", err)
	}
	f.checkWrites(t, ctx, pool, 0, 0, 0)
}
