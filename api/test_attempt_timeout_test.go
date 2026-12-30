package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTimeoutErrorCode(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errAttemptData, "test_attempt_invalid_data"},
		{&pgconn.PgError{Code: "23514", Message: "содержимое ответа"}, "23514"},
		{context.DeadlineExceeded, "deadline_exceeded"},
	} {
		if got := timeoutErrorCode(tc.err); got != tc.want {
			t.Fatalf("неверный код ошибки в журнале: %s", got)
		}
	}
}

func TestAttemptNextTimeout(t *testing.T) {
	end := attemptStartTime.Add(time.Minute)
	earlier := end.Add(-time.Second)
	overflow := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                 string
		test, part, question *time.Time
		want                 *time.Time
		invalid              bool
	}{
		{"Unlimited", nil, nil, nil, nil, false},
		{"QuestionOnly", nil, nil, &end, &end, false},
		{"TestFirst", &earlier, &end, &end, &earlier, false},
		{"SectionFirst", &end, &earlier, &end, &earlier, false},
		{"QuestionFirst", &end, &end, &earlier, &earlier, false},
		{"TestOverflow", &overflow, &end, nil, nil, true},
		{"SectionOverflow", &end, &overflow, nil, nil, true},
		{"QuestionOverflow", &end, nil, &overflow, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			part := attemptSection{deadline: tc.part, questions: map[int]attemptQuestion{
				0: {deadline: &attemptStartTime, expired: true},
				1: {deadline: tc.question},
			}}
			a := testAttempt{testDeadline: tc.test, sections: []attemptSection{part}}
			got, err := a.nextTimeout()
			if !sameAttemptTime(got, tc.want) || (err != nil) != tc.invalid {
				t.Fatalf("неверная граница %v, ожидалась %v: %v", got, tc.want, err)
			}
		})
	}
}

func testAssignmentTimeouts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Run("Unstarted", func(t *testing.T) { testTimeoutUnstarted(t, ctx, pool) })
	t.Run("Questions", func(t *testing.T) { testTimeoutQuestions(t, ctx, pool) })
	t.Run("ClockRollback", func(t *testing.T) { testClockRollback(t, ctx, pool) })
	t.Run("Boundaries", func(t *testing.T) { testTimeoutBoundaries(t, ctx, pool) })
	t.Run("Repeat", func(t *testing.T) { testTimeoutRepeat(t, ctx, pool) })
	t.Run("Workers", func(t *testing.T) { testTimeoutWorkers(t, ctx, pool) })
	t.Run("Invalid", func(t *testing.T) { testTimeoutInvalid(t, ctx, pool) })
	t.Run("Restart", func(t *testing.T) { testTimeoutRestart(t, ctx, pool) })
}

func testClockRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Run("Move", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := startAnswerSession(t, ctx, pool, s)
		p.send(t, 10, moveStep(2, "null"))
		cmd := moveStep(3, "null")
		got, err := fixtureStore(pool, 9*time.Second).transact(ctx, p.owner, p.request(cmd))
		if got != nil || !errors.Is(err, errAttemptData) {
			t.Fatalf("принят переход до выдачи текущего вопроса: %v", err)
		}
		// Тот же request_id должен остаться свободным, а редакция — прежней.
		p.send(t, 10, cmd)
	})
	for _, tc := range []struct {
		name    string
		at      time.Duration
		section int
		changes int64
	}{
		{"QuestionTimeout", 5 * time.Second, 1, 1},
		{"SectionTimeout", 30 * time.Second, 2, 2}, // смена раздела и первая выдача
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			seconds := 5
			s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
			p := startAnswerSession(t, ctx, pool, s)
			runTimeoutBatch(t, ctx, pool, tc.at)
			got, err := fixtureStore(pool, tc.at-time.Microsecond).state(ctx, p.owner, p.id)
			if got != nil || !errors.Is(err, errAttemptData) {
				t.Fatalf("выдано состояние раньше фонового перехода: %v", err)
			}
			got, err = fixtureStore(pool, tc.at).state(ctx, p.owner, p.id)
			if err != nil || got.state == nil || got.state.SectionNumber != tc.section || got.revision != p.out.revision+tc.changes {
				t.Fatalf("не удалось продолжить прохождение на границе таймера: %v", err)
			}
			if tc.section == 2 {
				checkTimeoutRows(t, ctx, pool, `SELECT started_at=$2 FROM test_assignment_answers
					WHERE assignment_id=$1 AND position=4`, p.id, attemptStartTime.Add(tc.at))
			} else if !*got.state.TimeExpired {
				t.Fatal("утрачено истечение таймера вопроса")
			}
		})
	}
}

func runTimeoutBatch(t *testing.T, ctx context.Context, pool *pgxpool.Pool, elapsed time.Duration) {
	t.Helper()
	worker := attemptTimeoutWorker{store: fixtureStore(pool, elapsed)}
	if err := worker.batch(ctx); err != nil || len(worker.retryAfter) != 0 {
		t.Fatalf("ошибка обработки сроков через %v: %v, отложены %v", elapsed, err, worker.retryAfter)
	}
}

// Проверяем именно запись обработчика: state мог бы сам обработать срок
// и скрыть ошибку, а также запустить таймер ещё не выданного вопроса.
func checkTimeoutRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(ctx, query, args...).Scan(&ok); err != nil || !ok {
		t.Fatalf("неверное состояние после обработки сроков: %v, %v", args, err)
	}
}

func testTimeoutUnstarted(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := seedAssignment(t, ctx, pool, storedSnapshot(t, 1), false)
	// Настоящие часы PostgreSQL. Первое назначение без срока, последнее
	// ещё доступно. Между ними на одну запись больше размера партии.
	_, err := pool.Exec(ctx, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
		source_type,creation_method,assignment_key,due_at)
		SELECT test_id,test_version_id,collaborator_id,'manual','manual',gen_random_uuid()::text,
		CASE WHEN n=0 THEN now()+interval '100 years' ELSE now()-n*interval '1 second' END
		FROM test_assignments CROSS JOIN generate_series(0,$2::int) n WHERE id=$1`, f.id, timeoutBatchSize+1)
	if err != nil {
		t.Fatal(err)
	}
	w := attemptTimeoutWorker{store: pgAttemptStore{pool: pool}}
	for _, count := range []int{timeoutBatchSize, timeoutBatchSize + 1, timeoutBatchSize + 1} {
		if err := w.batch(ctx); err != nil || len(w.retryAfter) != 0 {
			t.Fatalf("ошибка фонового истечения: %v, %v", err, w.retryAfter)
		}
		checkTimeoutRows(t, ctx, pool, `SELECT count(*) FILTER (WHERE status='expired')=$2
			AND bool_and(started_at IS NULL AND attempts_started=0 AND next_timeout_at IS NULL
			AND collaborator_fullname IS NULL AND ((status='assigned' AND revision=1)
				OR (status='expired' AND revision=2 AND finished_at=due_at AND finish_reason='deadline')))
			AND count(*) FILTER (WHERE status='assigned' AND (due_at IS NULL OR due_at > now()))=2
			FROM test_assignments WHERE collaborator_id=$1`, f.owner, count)
	}
	f.checkUnstarted(t, ctx, pool)
}

func testTimeoutQuestions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	first, second, last := 5, 6, 10
	for i, limit := range []*int{&first, &second} {
		settings := &s.Sections[0].Items[i].Question.Data.Settings
		settings.MaxAttempts, settings.TimeLimitSeconds = 2, limit
	}
	s.Sections[1].TimeLimitSeconds = &last
	s.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &first
	p := startAnswerSession(t, ctx, pool, s)
	p.send(t, 1, answerStep(wrongChoice))
	p.send(t, 2, moveStep(2, "null"))
	activity := p.out.serverTime
	for i, tc := range []struct {
		at       time.Duration
		next     int
		expired  int
		position int
	}{
		{5*time.Second - time.Microsecond, 5, 0, 2},
		{5 * time.Second, 8, 1, 2},
		{9 * time.Second, 30, 2, 2},
		{39 * time.Second, 40, 2, 4},
	} {
		runTimeoutBatch(t, ctx, pool, tc.at)
		checkTimeoutRows(t, ctx, pool, `SELECT a.revision=$2 AND a.next_timeout_at=$3 AND a.last_activity_at=$4
			AND p.last_activity_at=$4 AND p.current_position=$5 AND p.status='in_progress'
			AND (SELECT count(started_at)=2 AND count(question_deadline)=2
				AND count(*) FILTER (WHERE time_expired)=$6 AND bool_and(time_expired=answer_locked)
				AND count(answer)=1 AND sum(attempts_used)=1 FROM test_assignment_answers WHERE attempt_id=p.id)
			AND (SELECT count(*) FROM test_answer_attempts e JOIN test_assignment_answers b
				ON b.id=e.assignment_answer_id WHERE b.attempt_id=p.id)=1
			AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)=3
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
			p.id, p.out.revision+int64(i), attemptStartTime.Add(time.Duration(tc.next)*time.Second), activity, tc.position, tc.expired)
	}
	runTimeoutBatch(t, ctx, pool, time.Minute)
	checkTimeoutRows(t, ctx, pool, `SELECT status='completed' AND finished_at=$2 AND next_timeout_at IS NULL
		AND last_activity_at=$3 AND finish_reason='timeout' FROM test_assignments WHERE id=$1`,
		p.id, attemptStartTime.Add(40*time.Second), activity)
}

func testTimeoutBoundaries(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name, policy              string
		limit, due, end, sections int
		reason                    attemptFinishReason
	}{
		{"Hard", "hard", 20, 3, 3, 1, attemptDeadline},
		{"Soft", "soft", 8, 3, 8, 2, attemptTimeout},
		{"AllEqual", "hard", 5, 5, 5, 1, attemptDeadline},
		{"TestSectionQuestion", "hard", 5, 20, 5, 1, attemptTimeout},
		{"BothSections", "hard", 20, 20, 10, 2, attemptTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			s.Test.Data.DeadlinePolicy = tc.policy
			seconds := 5
			s.Sections[0].TimeLimitSeconds, s.Sections[1].TimeLimitSeconds = &seconds, &seconds
			s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
			f := seedAssignment(t, ctx, pool, s, false)
			start := attemptStartTime
			f.setWindow(t, ctx, pool, start, start.Add(time.Duration(tc.due)*time.Second), &tc.limit)
			out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
			if err != nil {
				t.Fatal(err)
			}
			if tc.policy == "soft" {
				runTimeoutBatch(t, ctx, pool, 4*time.Second)
				checkTimeoutRows(t, ctx, pool, `SELECT status='in_progress' AND revision=$2 AND next_timeout_at=$3
					FROM test_assignments WHERE id=$1`, f.id, out.revision, start.Add(5*time.Second))
			}
			runTimeoutBatch(t, ctx, pool, time.Hour)
			end := start.Add(time.Duration(tc.end) * time.Second)
			var data attemptData
			var ok bool
			err = pool.QueryRow(ctx, `SELECT a.status='completed' AND a.finished_at=$2 AND a.finish_reason=$3
				AND a.credited_attempt_id=p.id AND p.status='completed' AND p.finished_at=$2 AND p.finish_reason=$3
				AND a.revision=$4 AND p.revision=2 AND a.next_timeout_at IS NULL AND a.score=0
				AND (SELECT count(started_at)=1 AND count(score)=6 AND bool_and(NOT time_expired)
					FROM test_assignment_answers WHERE attempt_id=p.id), p.data
				FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
				WHERE a.id=$1`, f.id, end, tc.reason, out.revision+1).Scan(&ok, &data)
			if err != nil || !ok || len(data.Sections) != tc.sections || len(data.Results) != 2 {
				t.Fatalf("ошибка завершения по таймеру: %v, %+v", err, data)
			}
			for i, section := range data.Sections {
				next := start.Add(5 * time.Second)
				if i == tc.sections-1 {
					next = end
				}
				if !section.StartedAt.Equal(start) || !section.FinishedAt.Equal(next) || section.FinishReason != tc.reason {
					t.Fatalf("границы раздела сдвинулись: %+v", section)
				}
				start = next
			}
		})
	}
}

func testTimeoutRepeat(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := singleQuestionAssignment(t)
	s.Test.Data.DeadlinePolicy, s.Test.Data.Attempts.IntervalSeconds = "require_full_time", 8
	f := seedAssignment(t, ctx, pool, s, false)
	start, limit := attemptStartTime, 10
	f.setWindow(t, ctx, pool, start, start.Add(30*time.Second), &limit)
	out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil {
		t.Fatal(err)
	}
	finished := start.Add(10 * time.Second)
	closeAt := start.Add(20*time.Second + time.Microsecond)
	for _, at := range []time.Duration{15 * time.Second, 20 * time.Second} {
		runTimeoutBatch(t, ctx, pool, at)
		checkTimeoutRows(t, ctx, pool, `SELECT a.status='in_progress' AND a.revision=$2 AND a.expires_at IS NULL
			AND a.next_attempt_at=$3 AND a.next_timeout_at=$4 AND p.finished_at=$5 AND p.finish_reason='timeout'
			FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id WHERE a.id=$1`,
			f.id, out.revision+1, finished.Add(8*time.Second), closeAt, finished)
	}
	runTimeoutBatch(t, ctx, pool, closeAt.Sub(start))
	checkTimeoutRows(t, ctx, pool, `SELECT status='completed' AND revision=$2 AND finished_at=$3 AND credited_attempt_id=$4
		AND next_attempt_at IS NULL AND next_timeout_at IS NULL AND attempts_started=1 AND last_activity_at=$5
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=$1)=1
		FROM test_assignments WHERE id=$1`, f.id, out.revision+2, closeAt, out.attemptID, start)
}

// Независимое назначение по той же публикации со сроком на секунду позже.
func (p *answerSession) startTimeoutPeer(t *testing.T) string {
	t.Helper()
	var id string
	err := p.pool.QueryRow(p.ctx, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
		source_type,creation_method,assignment_key) SELECT test_id,test_version_id,collaborator_id,
		'manual','manual',gen_random_uuid()::text FROM test_assignments WHERE id=$1 RETURNING id::text`, p.id).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureStore(p.pool, time.Second).start(p.ctx, p.owner, id, answerID1, 1); err != nil {
		t.Fatal(err)
	}
	return id
}

func testTimeoutWorkers(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	seconds := 5
	settings := &s.Sections[0].Items[0].Question.Data.Settings
	settings.MaxAttempts, settings.TimeLimitSeconds = 2, &seconds
	p := startAnswerSession(t, ctx, pool, s)
	// Вызов часов внутри транзакции означает, что уже взяты все блокировки.
	// Пока ответ сотрудника не зафиксирован, другой обработчик на отдельном
	// соединении должен пропустить его без ожидания и без отметки об ошибке.
	employee := pgAttemptStore{pool: pool, now: func() time.Time {
		runTimeoutBatch(t, ctx, pool, 5*time.Second)
		return attemptStartTime.Add(5*time.Second - time.Microsecond)
	}}
	got, err := employee.transact(ctx, p.owner, p.request(answerStep(wrongChoice)))
	if err != nil || got.revision != p.revision+1 || *got.state.AttemptsUsed != 1 {
		t.Fatalf("утрачен принятый ответ: %v", err)
	}
	p.out = got
	other := p.startTimeoutPeer(t)
	// Первый обработчик удерживает раннюю строку до COMMIT. Второй
	// завершает соседнее назначение, не дожидаясь первого.
	at := attemptStartTime.Add(2 * time.Minute)
	first := pgAttemptStore{pool: pool, now: func() time.Time {
		runTimeoutBatch(t, ctx, pool, 2*time.Minute)
		checkTimeoutRows(t, ctx, pool, `SELECT status='completed' AND revision=3 AND finished_at=$2
			FROM test_assignments WHERE id=$1`, other, attemptStartTime.Add(91*time.Second))
		return at
	}}
	id, err := first.processTimeout(ctx, activeTimeout, &at, []string{})
	if err != nil || id != p.id {
		t.Fatalf("обработано другое назначение: %s, %v", id, err)
	}
	runTimeoutBatch(t, ctx, pool, 2*time.Minute)
	late, err := fixtureStore(pool, 2*time.Minute).transact(ctx, p.owner, p.request(answerStep(rightChoice)))
	if !errors.Is(err, errAssignmentRevision) || late.revision != got.revision+1 || late.acceptedRevision != 0 {
		t.Fatalf("принят запоздалый ответ: %+v, %v", late, err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT a.status='completed' AND a.revision=$2 AND p.revision=3
		AND a.finished_at=$3 AND p.finished_at=$3 AND p.score=0 AND b.answer_locked AND b.time_expired
		AND b.attempts_used=1 AND b.score=0 AND NOT b.is_correct
		AND (SELECT count(*)=1 AND bool_and(answer=b.answer) FROM test_answer_attempts WHERE assignment_answer_id=b.id)
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)=2
		FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=$1 AND b.position=1`,
		p.id, got.revision+1, attemptStartTime.Add(90*time.Second))
}

func testTimeoutInvalid(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := startAnswerSession(t, ctx, pool, storedSnapshot(t, 2))
	other := p.startTimeoutPeer(t)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_attempts SET data=data-'sections' WHERE id=$1`, p.attemptID); err != nil {
		t.Fatal(err)
	}
	w := attemptTimeoutWorker{store: fixtureStore(pool, 2*time.Minute)}
	if err := w.batch(ctx); err != nil || len(w.retryAfter) != 1 || w.retryAfter[p.id].IsZero() {
		t.Fatalf("повреждённое назначение не изолировано: %v, %v", err, w.retryAfter)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT status='completed' AND revision=3 FROM test_assignments WHERE id=$1`, other)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_attempts SET data=data || '{"sections":[]}' WHERE id=$1`, p.attemptID); err != nil {
		t.Fatal(err)
	}
	if err := w.batch(ctx); err != nil {
		t.Fatal(err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT status='in_progress' AND revision=$2 FROM test_assignments WHERE id=$1`, p.id, p.revision)
	w.retryAfter[p.id] = time.Time{}
	if err := w.batch(ctx); err != nil || len(w.retryAfter) != 0 {
		t.Fatalf("не возобновлена обработка после исправления: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT status='completed' AND revision=$2 FROM test_assignments WHERE id=$1`, p.id, p.revision+1)
}

func testTimeoutRestart(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := startAnswerSession(t, ctx, pool, storedSnapshot(t, 2))
	// При остановке API уже захваченное назначение должно освободиться
	// без частично записанных данных и без ожидания следующего тика.
	stopping, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	calls := 0
	w := attemptTimeoutWorker{store: pgAttemptStore{pool: pool, now: func() time.Time {
		calls++
		if calls == 2 { // после захвата строк, до записи
			cancel()
		}
		return attemptStartTime.Add(time.Hour)
	}}}
	w.run(stopping, time.Second)
	if calls != 2 || !errors.Is(stopping.Err(), context.Canceled) || len(w.retryAfter) != 0 {
		t.Fatalf("не прервана текущая партия: %d, %v", calls, stopping.Err())
	}
	p.checkWrites(t, ctx, pool, 0, 0, 1)

	// Новый пул после перезапуска. Первое подключение временно недоступно.
	cfg := pool.Config()
	var connections atomic.Int32
	cfg.BeforeConnect = func(context.Context, *pgx.ConnConfig) error {
		if connections.Add(1) == 1 {
			return errors.New("временная недоступность PostgreSQL")
		}
		return nil
	}
	fresh, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	restarted := attemptTimeoutWorker{store: fixtureStore(fresh, time.Hour)}
	running, stop := context.WithTimeout(ctx, 5*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		restarted.run(running, 10*time.Millisecond)
	}()
	defer func() {
		stop()
		<-done
	}()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			t.Fatal("обработчик не восстановил работу после ошибки подключения")
		case <-tick.C:
			var completed bool
			if err := pool.QueryRow(ctx, "SELECT status='completed' FROM test_assignments WHERE id=$1", p.id).Scan(&completed); err != nil {
				t.Fatal(err)
			}
			if completed {
				checkTimeoutRows(t, ctx, pool, `SELECT revision=$2 AND finished_at=$3 AND last_activity_at=$4
					AND next_timeout_at IS NULL FROM test_assignments WHERE id=$1`, p.id, p.revision+1,
					attemptStartTime.Add(90*time.Second), attemptStartTime)
				return
			}
		}
	}
}
