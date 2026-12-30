package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAttemptIssueAfterSectionTimeout(t *testing.T) {
	s := storedSnapshot(t, 3)
	seconds := 8
	s.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	v, _ := storedVariant(t, s)
	start := attemptStartTime
	active := newTestAttempt(v, start, s.Test.TimeLimitSeconds, nil)
	active.issueQuestion(start)
	a := lockedAssignment{active: active, snapshot: s, now: start.Add(40 * time.Second), attemptsStarted: 1}
	if active.advance(a.now) != 1 {
		t.Fatal("ожидалась смена раздела")
	}
	var receipt assignmentReceipt
	a.fillReceipt(&receipt)
	if receipt.state != nil || len(active.currentSection().questions) != 0 {
		t.Fatal("подтверждение открыло вопрос без выдачи")
	}
	if !a.resume() || a.resume() || a.updateDeadlines() != nil {
		t.Fatal("первая выдача должна менять состояние ровно один раз")
	}
	a.fillReceipt(&receipt)
	deadline := a.now.Add(8 * time.Second)
	if receipt.state.QuestionNumber != 4 || !sameAttemptTime(receipt.questionDeadline, &deadline) ||
		!sameAttemptTime(a.nextTimeoutAt, &deadline) || !active.currentSection().startedAt.Equal(start.Add(30*time.Second)) {
		t.Fatal("срок вопроса должен отсчитываться от выдачи, срок раздела — от перехода")
	}
	checkPlayerSecrets(t, builderJSON(t, receipt.state), false, false)
	if active.advance(deadline) != 1 || a.updateDeadlines() != nil || !sameAttemptTime(a.nextTimeoutAt, active.testDeadline) {
		t.Fatal("истёкший срок вопроса остался ближайшим таймером")
	}
	a.before = &attemptRecord{data: attemptData{Legacy: true}}
	a.fillReceipt(&receipt)
	if receipt.assignment.AttemptLimit != 1 || receipt.assignment.AttemptsRemaining != 0 || !*receipt.state.TimeExpired {
		t.Fatal("не учтены ограничения перенесённой попытки")
	}
}

func testResume(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := variantSnapshotV3(t, false)
	f := seedAssignment(t, ctx, pool, s, false)
	questionID := s.Sections[0].Items[0].QuestionID
	if _, err := pool.Exec(ctx, `INSERT INTO questions (id,title,content) VALUES ($1,'Вопрос','Текущий текст')`, questionID); err != nil {
		t.Fatal(err)
	}
	var org, subdivision, position string
	err := pool.QueryRow(ctx, `WITH o AS (INSERT INTO orgs (name) VALUES ('Компания') RETURNING id),
		d AS (INSERT INTO subdivisions (name,org_id) SELECT 'Отдел',id FROM o RETURNING id,org_id),
		p AS (INSERT INTO positions (name,subdivision_id,collaborator_id) SELECT 'Специалист',id,$1 FROM d RETURNING id)
		SELECT d.org_id::text,d.id::text,p.id::text FROM d,p`, f.owner).Scan(&org, &subdivision, &position)
	if err != nil {
		t.Fatal(err)
	}
	// Время подготовки не входит в лимит и период выполнения задания.
	prepared := attemptStartTime.Add(2 * time.Second)
	now := attemptStartTime
	store := pgAttemptStore{pool: pool, now: func() time.Time {
		at := now
		now = prepared.Add(999 * time.Nanosecond)
		return at
	}}
	out, err := store.start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.state == nil || out.serverTime != prepared || !out.testDeadline.Equal(prepared.Add(90*time.Second)) ||
		out.state.QuestionsCount != 5 || !out.sectionDeadline.Equal(prepared.Add(30*time.Second)) {
		t.Fatalf("не сформирован индивидуальный вариант: %v", err)
	}
	checkPlayerSecrets(t, builderJSON(t, out.state), false, false)
	// Сравниваем все записи варианта, включая позиции, порядок UUID, сроки и редакции.
	saved := func() string {
		t.Helper()
		var data string
		err := pool.QueryRow(ctx, `SELECT jsonb_agg(to_jsonb(b) ORDER BY position)::text
			FROM test_assignment_answers b WHERE attempt_id=$1`, out.attemptID).Scan(&data)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := saved()
	for query, id := range map[string]string{
		"UPDATE collaborators SET lastname='Новая фамилия' WHERE id=$1":                   f.owner,
		"UPDATE positions SET name='Руководитель' WHERE id=$1":                            position,
		"UPDATE subdivisions SET name='Новый отдел' WHERE id=$1":                          subdivision,
		"UPDATE orgs SET name='Новая компания' WHERE id=$1":                               org,
		"UPDATE tests SET name='Другой тест', status='archive' WHERE id=$1":               s.Test.ID,
		"UPDATE questions SET content='Новая формулировка', status='archive' WHERE id=$1": questionID,
	} {
		if tag, err := pool.Exec(ctx, query, id); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("не выполнена правка %s: %v", query, err)
		}
	}
	fresh, err := pgxpool.NewWithConfig(ctx, pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	for _, elapsed := range []time.Duration{3 * time.Second, 6 * time.Second} {
		other := fixtureStore(fresh, elapsed)
		if got, err := other.state(ctx, answerID2, f.id); got != nil || !errors.Is(err, errAssignmentNotFound) {
			t.Fatalf("чужое состояние доступно после входа: %v", err)
		}
		got, err := other.state(ctx, f.owner, f.id)
		if err != nil || got.status != "in_progress" || got.attemptID != out.attemptID || got.revision != out.revision ||
			got.acceptedRevision != 0 || !reflect.DeepEqual(got.state, out.state) || !reflect.DeepEqual(got.assignment, out.assignment) ||
			!sameAttemptTime(got.testDeadline, out.testDeadline) || !sameAttemptTime(got.sectionDeadline, out.sectionDeadline) ||
			!sameAttemptTime(got.questionDeadline, out.questionDeadline) || saved() != before {
			t.Fatalf("после повторного входа изменился вариант или прогресс: %v", err)
		}
	}
	var valid bool
	err = fresh.QueryRow(ctx, `SELECT a.collaborator_fullname='Участник' AND a.org_id=$2 AND a.org_name='Компания'
		AND a.subdivision_id=$3 AND a.subdivision_name='Отдел' AND a.position_id=$4 AND a.position_name='Специалист'
		AND a.started_at=$5 AND a.last_activity_at=$5 AND a.effective_due_at=$6 AND a.attempts_started=1
		AND p.revision=1 AND p.last_activity_at=$5 AND p.issued_count=5
		AND (SELECT count(*) FROM test_assignment_commands c WHERE c.assignment_id=a.id)=1
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		f.id, org, subdivision, position, prepared, prepared.Add(7*24*time.Hour)).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("изменились кадровый снимок, сроки или редакции: %v", err)
	}
	// После истечения таймера state не расходует оставшиеся запуски.
	late := fixtureStore(fresh, 2*time.Minute)
	for range 2 {
		got, err := late.state(ctx, f.owner, f.id)
		if err != nil || got.state != nil || got.attemptID != "" || got.status != "in_progress" || got.revision != out.revision+1 {
			t.Fatalf("не сохранено истечение первой попытки: %v", err)
		}
	}
	err = fresh.QueryRow(ctx, `SELECT a.credited_attempt_id=p.id AND a.attempts_started=1 AND a.expires_at IS NULL
		AND p.finished_at=$2 AND p.finish_reason='timeout' AND p.status='completed'
		AND (SELECT count(started_at) FROM test_assignment_answers WHERE attempt_id=p.id)=1
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		f.id, out.testDeadline).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("во время отсутствия был открыт лишний вопрос или потерян срок: %v", err)
	}
}

func testExpiredBeforeStart(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := seedAssignment(t, ctx, pool, storedSnapshot(t, 1), false)
	f.setWindow(t, ctx, pool, attemptStartTime, attemptStartTime.Add(time.Second), nil)
	before, err := fixtureStore(pool, 0).state(ctx, f.owner, f.id)
	if err != nil || before.status != "assigned" || before.state != nil || before.revision != f.revision {
		t.Fatalf("чтение незапущенного назначения изменило его: %v", err)
	}
	store := fixtureStore(pool, time.Second)
	for range 2 {
		expired, err := store.state(ctx, f.owner, f.id)
		if err != nil || expired.status != "expired" || expired.state != nil || expired.revision != f.revision+1 {
			t.Fatalf("не зафиксировано однократное истечение срока: %v", err)
		}
	}
	if _, err := store.start(ctx, f.owner, f.id, answerID1, f.revision+1); !errors.Is(err, errAttemptClosed) {
		t.Fatalf("запуск закрытого назначения: %v", err)
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT finished_at=due_at AND started_at IS NULL AND attempts_started=0
		AND collaborator_fullname IS NULL AND NOT EXISTS (SELECT FROM test_assignment_commands WHERE assignment_id=$1)
		FROM test_assignments WHERE id=$1`, f.id).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("истечение срока до запуска изменило прохождение: %v", err)
	}
}

func testResumeTimers(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	s.Test.Data.DeadlinePolicy = "hard"
	seconds := 5
	settings := &s.Sections[0].Items[0].Question.Data.Settings
	settings.MaxAttempts, settings.TimeLimitSeconds = 2, &seconds
	s.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	f := seedAssignment(t, ctx, pool, s, false)
	start := attemptStartTime
	due := start.Add(time.Minute)
	f.setWindow(t, ctx, pool, start, due, nil)
	out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID3, f.revision)
	if err != nil || out.state == nil || !out.testDeadline.Equal(due) || !out.questionDeadline.Equal(start.Add(5*time.Second)) ||
		out.state.Display.ShowTimer || *out.state.TimeExpired {
		t.Fatalf("не установлен таймер первого вопроса: %v", err)
	}
	f.revision, f.attemptID, f.itemID = out.revision, out.attemptID, out.state.Question.ItemID
	accepted, err := fixtureStore(pool, time.Second).transact(ctx, f.owner, f.command(), fixtureSubmit)
	if err != nil {
		t.Fatal(err)
	}
	read := func(elapsed time.Duration) *assignmentReceipt {
		t.Helper()
		got, err := fixtureStore(pool, elapsed).state(ctx, f.owner, f.id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(5*time.Second - time.Microsecond); got.revision != accepted.revision || !reflect.DeepEqual(got.state, accepted.state) {
		t.Fatal("при повторном входе до срока изменился принятый ответ")
	}
	for _, elapsed := range []time.Duration{5 * time.Second, 29 * time.Second} {
		got := read(elapsed)
		if got.revision != accepted.revision+1 || !*got.state.TimeExpired || !*got.state.AnswerLocked ||
			*got.state.AttemptsUsed != 1 || !reflect.DeepEqual(got.state.Answer, accepted.state.Answer) {
			t.Fatal("истечение таймера утратило ответ или повторно изменило редакцию")
		}
		f.checkWrites(t, ctx, pool, 2, 1, 2)
	}
	next := read(40 * time.Second)
	if next.state.SectionNumber != 2 || next.state.Position != 1 || next.state.AnsweredCount != 1 ||
		next.revision != accepted.revision+2 || !next.questionDeadline.Equal(start.Add(45*time.Second)) {
		t.Fatal("не открыта первая позиция следующего раздела после отсутствия")
	}
	if got := read(44 * time.Second); got.revision != next.revision || !reflect.DeepEqual(got.state, next.state) {
		t.Fatal("повторная выдача изменила начало вопроса")
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT p.current_position=4 AND p.section_started_at=$2 AND b.started_at=$3
		AND b.question_deadline=$4 AND a.next_timeout_at=$4 AND a.last_activity_at=$3 AND p.last_activity_at=$3
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=$1 AND b.position=4`,
		f.id, start.Add(30*time.Second), start.Add(40*time.Second), next.questionDeadline).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("не сохранены сроки раздела и момент первой выдачи: %v", err)
	}
	for range 2 {
		got := read(2 * time.Minute)
		if got.status != "completed" || got.state != nil || got.revision != next.revision+1 {
			t.Fatal("выдан просроченный вопрос или повторно записано истечение срока")
		}
	}
	err = pool.QueryRow(ctx, `SELECT a.finished_at=$2 AND p.finished_at=$2 AND p.status='completed'
		AND a.finish_reason='deadline' AND a.next_timeout_at IS NULL AND a.credited_attempt_id=p.id
		AND (SELECT count(score) FROM test_assignment_answers WHERE attempt_id=p.id)=6
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`, f.id, due).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("восстановление не зафиксировало истечение срока: %v", err)
	}
}
