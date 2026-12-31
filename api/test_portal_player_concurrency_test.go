package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func (p *portalPlaySession) history(t *testing.T) string {
	t.Helper()
	return publishedHistory(t, p.ctx, p.pool, testPublication{ID: p.version.TestVersionID})
}

func checkPlayError(t *testing.T, w *httptest.ResponseRecorder, status int, want any) {
	t.Helper()
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("ожидался HTTP %d без кэширования, получен %d", status, w.Code)
	}
	checkBuilderJSON(t, want, w.Body.String())
}

func (db portalPlayDB) concurrency(t *testing.T) {
	for _, tc := range []struct {
		name            string
		sameKey, answer bool
	}{
		{"StartSameKey", true, false},
		{"StartDifferentKeys", false, false},
		{"AnswerKeyConflict", true, true},
		{"AnswerRevisionConflict", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := db.assign(t, storedSnapshot(t, 3), assignmentPeriod{})
			first := attemptCommand{action: startAttempt}
			second := first
			if tc.answer {
				p.send(t, first)
				first, second = answerStep(wrongChoice), answerStep(rightChoice)
			}
			key, body := p.command(t, first)
			otherKey, otherBody := p.command(t, second)
			if tc.sameKey {
				otherBody = bytes.Replace(otherBody, []byte(otherKey), []byte(key), 1)
				otherKey = key
			}

			// Обе вкладки прошли RequireAuth и ждут одну строку назначения.
			// Определяем победителя по подтверждению, а не порядку возврата HTTP.
			type tab struct {
				key  string
				step attemptCommand
				w    *httptest.ResponseRecorder
			}
			call := func(key string, step attemptCommand, body []byte) func(context.Context) tab {
				return func(ctx context.Context) tab { return tab{key, step, p.postContext(ctx, body)} }
			}
			tabs := blockedRequests(t, db.ctx, db.pool, lockAssignmentRow, []any{p.id},
				call(key, first, body), call(otherKey, second, otherBody))
			win, other := tabs[0], tabs[1]
			if win.w.Code != 200 || questionResult[PortalPlayerConfirmation](t, win.w, 200).Replayed {
				win, other = other, win
			}
			got := p.accept(t, win.step, win.key, win.w)
			switch {
			case !tc.sameKey:
				checkPlayError(t, other.w, 409, errAssignmentRevision.testError)
			case tc.answer:
				checkPlayError(t, other.w, 409, errAssignmentRequest.testError)
			default:
				want := *got.PortalPlayerConfirmation
				want.Replayed = true
				got.PortalPlayerConfirmation = &want
				p.response(t, other.w)
				checkBuilderJSON(t, got, other.w.Body.String())
			}
			p.unchanged(t)
			events := int64(0)
			if tc.answer {
				events = 1
				correct := string(win.step.answer) == rightChoice
				if !bytes.EqualFold(builderJSON(t, got.State.Answer), win.step.answer) ||
					*got.State.AttemptsUsed != 1 || *got.State.AnswerLocked != correct {
					t.Fatal("состояние расходится с единственным принятым ответом")
				}
				checkAttemptRows(t, db.ctx, db.pool, `SELECT b.is_correct=$2 AND b.answer=e.answer AND e.is_correct=$2
					AND b.answer-'schema_version'=$3::jsonb AND b.attempts_used=1
					FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
					WHERE b.attempt_id=$1 AND b.position=1`, got.AttemptID, correct, builderJSON(t, got.State.Answer))
			}
			storedAssignmentFixture{id: p.id, revision: 2}.checkWrites(t, db.ctx, db.pool, events, events, 1+events)
			checkAttemptRows(t, db.ctx, db.pool, `SELECT attempts_started=1 AND active_attempt_id=$2
				AND (SELECT count(*)=1 FROM test_assignment_attempts WHERE assignment_id=$1)
				FROM v_test_assignments WHERE id=$1`, p.id, got.AttemptID)
		})
	}
	t.Run("LostReceipt", db.lostReceipt)
	t.Run("LateAnswer", db.lateAnswer)
}

func (p *portalPlaySession) replay(t *testing.T, body []byte, confirmation PortalPlayerConfirmation) {
	t.Helper()
	want := p.out
	confirmation.Replayed = true
	want.PortalPlayerConfirmation, want.ServerTime = &confirmation, p.now
	w := p.post(body)
	p.response(t, w)
	checkBuilderJSON(t, want, w.Body.String())
}

func (db portalPlayDB) lostReceipt(t *testing.T) {
	s := storedSnapshot(t, 3)
	s.Sections = s.Sections[:1]
	s.Test.Data.Attempts.AllowAfterPass = true
	p := db.assign(t, s, assignmentPeriod{})
	var oldAnswer []byte
	var oldConfirmation PortalPlayerConfirmation
	for _, step := range []attemptCommand{
		{action: startAttempt}, answerStep(rightChoice), moveStep(2, "null"), finishStep("null"),
		{action: nextAttempt}, finishStep("null"), {action: finalizeAssignment},
	} {
		key, body := p.command(t, step)
		attempt, revision := p.out.AttemptID, p.out.Revision+1
		// Первый ответ потерян целиком. Через новый обработчик читаем
		// состояние и запрашиваем исходное подтверждение.
		p.post(body)
		before := p.history(t)
		p.now = p.now.Add(time.Second)
		p.connect(db.pool, rotateVariant)
		got := p.read(t)
		if got.Revision != revision {
			t.Fatalf("команда %s не зафиксирована ровно один раз", step.action)
		}
		if step.action == startAttempt || step.action == nextAttempt {
			attempt = got.AttemptID
			if !questionUUID.MatchString(attempt) || attempt == oldConfirmation.AcceptedAttemptID || got.State == nil || got.State.Answer != nil {
				t.Fatal("после потери ответа не восстановлена новая попытка")
			}
		}
		want := PortalPlayerConfirmation{RequestID: key, AcceptedAttemptID: attempt, AcceptedRevision: revision}
		p.replay(t, body, want)
		if step.action == submitAnswer {
			oldAnswer, oldConfirmation = body, want
		} else if oldAnswer != nil {
			// После перехода, закрытия и нового запуска подтверждение остаётся
			// прежним, но вопрос или сводка должны соответствовать текущей фазе.
			p.replay(t, oldAnswer, oldConfirmation)
		}
		if step.action == nextAttempt {
			// У нового запуска то же размещение. Даже с актуальной редакцией
			// новый запрос с UUID закрытой попытки должен быть отклонён.
			_, current := p.command(t, answerStep(rightChoice))
			late := bytes.Replace(current, []byte(attempt), []byte(oldConfirmation.AcceptedAttemptID), 1)
			checkPlayError(t, p.post(late), 409, errAttemptClosed)
		}
		if p.history(t) != before {
			t.Fatalf("повтор %s изменил историю прохождения", step.action)
		}
	}
	checkAttemptRows(t, db.ctx, db.pool, `SELECT status='completed' AND revision=8 AND attempts_started=2
		AND credited_attempt_id=$2 AND (SELECT count(*)=7 FROM test_assignment_commands WHERE assignment_id=$1)
		AND (SELECT count(*)=1 AND bool_and(b.attempt_id=$2 AND e.answer=b.answer AND e.is_correct)
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE b.assignment_id=$1)
		FROM test_assignments WHERE id=$1`, p.id, oldConfirmation.AcceptedAttemptID)
}

func (db portalPlayDB) lateAnswer(t *testing.T) {
	p := db.assign(t, storedSnapshot(t, 3), assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	_, stale := p.command(t, answerStep(rightChoice))
	p.send(t, answerStep(wrongChoice))
	before := p.history(t)
	checkPlayError(t, p.post(stale), 409, errAssignmentRevision.testError)
	if p.history(t) != before {
		t.Fatal("устаревший ответ израсходовал последнюю отправку")
	}

	p.send(t, moveStep(2, "null"))
	_, move := p.command(t, moveStep(3, answerIDs("option_ids", answerID2)))
	late := bytes.Replace(move, []byte(p.out.State.Question.ItemID), []byte(first.State.Question.ItemID), 1)
	before = p.history(t)
	checkPlayError(t, p.post(late), 400, invalidTestField("item_id", "Укажите UUID текущего размещения"))
	if p.history(t) != before {
		t.Fatal("запоздалый item_id изменил ответ или позицию")
	}
	p.unchanged(t)
}

func (db portalPlayDB) locks(t *testing.T) {
	for _, action := range []string{"extend", "cancel"} {
		t.Run(action+"/AdminFirst", func(t *testing.T) { db.adminRace(t, action, true) })
		t.Run(action+"/PortalFirst", func(t *testing.T) { db.adminRace(t, action, false) })
	}
	for _, reason := range []string{"Dismissal", "Logout", "SessionExpiry"} {
		t.Run(reason, func(t *testing.T) { db.revokeDuringAnswer(t, reason) })
	}
	t.Run("Credentials", db.changeCredentialsDuringAnswer)
}

func (db portalPlayDB) adminRace(t *testing.T, action string, adminFirst bool) {
	s := storedSnapshot(t, 3)
	s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "hard", nil
	limit := 3600
	due := attemptInstant(time.Now().Add(10 * time.Minute))
	p := db.assign(t, s, assignmentPeriod{DueAt: &due, TimeLimitSeconds: &limit})
	start := p.send(t, attemptCommand{action: startAttempt})
	step := answerStep(wrongChoice)
	key, body := p.command(t, step)
	var in assignmentInput = &assignmentCancelInput{start.Revision, "Отмена во время прохождения"}
	extended := due.Add(10 * time.Minute)
	if action == "extend" {
		in = &assignmentExtendInput{start.Revision, extended}
	}
	post := assignmentPost(t, db.admin, "/"+p.id+"/"+action, p.id, in)
	var change, answer *httptest.ResponseRecorder
	first := func(ctx context.Context) { change = post(ctx) }
	second := func(ctx context.Context) { answer = p.postContext(ctx, body) }
	if !adminFirst {
		first, second = second, first
	}
	races := assignmentRaces{ctx: db.ctx, pool: db.pool}
	races.queue(t, lockAssignmentRow, p.id, first, second)
	status := "in_progress"
	if adminFirst {
		checkAssignmentChange(t, change, p.id, start.Revision+1)
		checkPlayError(t, answer, 409, errAssignmentRevision.testError)
		if action == "extend" {
			due = extended
		} else {
			status = "cancelled"
		}
	} else {
		p.accept(t, step, key, answer)
		assignmentConflict(t, change, "revision_conflict", "")
	}
	saved := !adminFirst
	state := p.read(t)
	if state.Status != status || state.Revision != start.Revision+1 ||
		status == "in_progress" && (state.AttemptID != start.AttemptID || !sameAttemptTime(state.TestDeadline, &due) ||
			(state.State.Answer != nil) != saved) {
		t.Fatal("состояние Portal не соответствует порядку записи ответа и изменения назначения")
	}
	checkAttemptRows(t, db.ctx, db.pool, `SELECT a.revision=$2 AND a.status=$3 AND p.status=$3
		AND a.due_at=$4 AND p.effective_due_at=$4 AND a.effective_due_at=$4
		AND (SELECT count(*)=(NOT $5)::int FROM test_assignment_operations WHERE assignment_id=a.id AND action=$6)
		AND (SELECT count(*)=1+$5::int FROM test_assignment_commands WHERE assignment_id=a.id)
		AND (SELECT count(*)=$5::int FROM test_answer_attempts e
			JOIN test_assignment_answers b ON b.id=e.assignment_answer_id WHERE b.assignment_id=a.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, state.Revision, status, due, saved, action)
}

const lockLastAnswer = "SELECT FROM test_assignment_answers WHERE assignment_id=$1 AND position=6 FOR UPDATE"
const lockPlayerSession = "SELECT FROM portal_sessions WHERE collaborator_id=$1 FOR UPDATE"

func (db portalPlayDB) changeCredentialsDuringAnswer(t *testing.T) {
	p := db.assign(t, storedSnapshot(t, 3), assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	_, body := p.command(t, answerStep(rightChoice))
	before := p.history(t)
	mux := http.NewServeMux()
	auth := &authService{store: pgAuthStore{db.pool}, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	registerEmployees(mux, auth, db.pool)
	admin := db.admin
	admin.handler = auth.csrf(mux)
	path := "/admin/collaborators/" + p.owner
	card := questionResult[employeeInput](t, admin.request(db.ctx, "GET", path, nil), 200)
	edit := builderJSON(t, map[string]any{"updated_at": card.UpdatedAt, "lastname": card.Lastname,
		"login": "new-" + p.owner, "portal_password": "test-" + p.owner})

	// PUT дошёл до удаления сессии, а команда уже прошла проверку cookie.
	// Оба запроса должны брать portal_credentials до portal_sessions.
	var change, answer *httptest.ResponseRecorder
	races := assignmentRaces{ctx: db.ctx, pool: db.pool}
	races.queue(t, lockPlayerSession, p.owner,
		func(ctx context.Context) { change = admin.request(ctx, "PUT", path, edit) },
		func(ctx context.Context) { answer = p.postContext(ctx, body) })
	if questionResult[struct{ ID string }](t, change, 200).ID != p.owner {
		t.Fatal("не удалось изменить доступ сотрудника")
	}
	checkPlayError(t, answer, 401, map[string]string{"error": "Unauthorized"})
	if p.history(t) != before {
		t.Fatal("после смены логина и пароля принят ответ со старой сессией")
	}
}

func (p *portalPlaySession) logout(ctx context.Context) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	auth := &authService{store: portalStore{p.pool}, portal: true, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	auth.register(mux)
	client := p.client
	client.handler = auth.csrf(mux)
	return client.request(ctx, "POST", "/portal/auth/logout", nil)
}

func (db portalPlayDB) revokeDuringAnswer(t *testing.T, reason string) {
	p := db.assign(t, storedSnapshot(t, 3), assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	_, body := p.command(t, answerStep(rightChoice))
	before := p.history(t)
	ctx, cancel := context.WithTimeout(db.ctx, 10*time.Second)
	defer cancel()
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	stmt, id := lockLastAnswer, p.id
	if reason == "SessionExpiry" {
		// Фиксируем срок до захвата строки, чтобы ожидающий SELECT видел
		// действующую сессию и после ожидания не перечитывал изменённую строку.
		p.exec(t, `UPDATE portal_sessions SET expires_at=clock_timestamp()+interval '1 second'
			WHERE collaborator_id=$1`, p.owner)
		stmt, id = lockPlayerSession, p.owner
	}
	if tag, err := tx.Exec(ctx, stmt, id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("блокировка строки для %s: %v, %v", reason, tag, err)
	}
	// После проверки cookie команда ждёт последний вопрос или саму сессию.
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- p.postContext(ctx, body) }()
	waitForBlockedRequests(t, ctx, tx, done, 1)
	switch reason {
	case "SessionExpiry":
		if _, err := tx.Exec(ctx, `SELECT pg_sleep_until(expires_at) FROM portal_sessions WHERE collaborator_id=$1`, p.owner); err != nil {
			t.Fatal(err)
		}
	case "Dismissal":
		mux := http.NewServeMux()
		config := authConfig{origins: map[string]bool{questionOrigin: true}}
		auth := &authService{store: pgAuthStore{db.pool}, config: config}
		registerEmployees(mux, auth, db.pool)
		admin := db.admin
		admin.handler = auth.csrf(mux)
		path := "/admin/collaborators/" + p.owner
		card := questionResult[employeeInput](t, admin.request(ctx, "GET", path, nil), 200)
		edit := builderJSON(t, map[string]any{"updated_at": card.UpdatedAt, "lastname": card.Lastname, "is_dismiss": true})
		saved := questionResult[struct{ ID string }](t, admin.request(ctx, "PUT", path, edit), 200)
		if saved.ID != p.owner {
			t.Fatal("увольнение не зафиксировано")
		}
	case "Logout":
		if w := p.logout(ctx); w.Code != 204 {
			t.Fatalf("ошибка выхода из Portal: HTTP %d", w.Code)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-done:
		checkPlayError(t, w, 401, map[string]string{"error": "Unauthorized"})
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if p.history(t) != before {
		t.Fatal("команда изменила прохождение после отзыва доступа")
	}
	if reason == "SessionExpiry" {
		checkAttemptRows(t, db.ctx, db.pool, `SELECT expires_at<=clock_timestamp()
			FROM portal_sessions WHERE collaborator_id=$1`, p.owner)
		return
	}
	checkAttemptRows(t, db.ctx, db.pool, `SELECT is_dismiss=$2 AND NOT EXISTS
		(SELECT FROM portal_sessions WHERE collaborator_id=$1) FROM collaborators WHERE id=$1`, p.owner, reason == "Dismissal")
}

func (db portalPlayDB) answerTimeout(t *testing.T) {
	for _, tc := range []struct {
		name                string
		before, workerFirst bool
	}{
		{"BeforeDeadline", true, false},
		{"AtDeadline", false, false},
		{"WorkerFirst", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			seconds := 5
			settings := &s.Sections[0].Items[0].Question.Data.Settings
			settings.TimeLimitSeconds, settings.MaxAttempts = &seconds, 2
			p := db.assign(t, s, assignmentPeriod{})
			start := p.send(t, attemptCommand{action: startAttempt})
			deadline := p.now.Add(5 * time.Second)
			if !sameAttemptTime(start.QuestionDeadline, &deadline) {
				t.Fatal("не запущен таймер вопроса")
			}
			step := answerStep(wrongChoice)
			key, body := p.command(t, step)
			p.now = deadline
			if tc.before {
				p.now = deadline.Add(-time.Microsecond)
			}
			// В этой БД могут остаться незавершённые попытки других сценариев.
			var skip []string
			if err := db.pool.QueryRow(db.ctx, "SELECT ARRAY(SELECT id::text FROM test_assignments WHERE id<>$1)", p.id).Scan(&skip); err != nil {
				t.Fatal(err)
			}
			worker := pgAttemptStore{pool: db.pool, now: func() time.Time { return deadline }}
			run := func(ctx context.Context) (string, error) {
				return worker.processTimeout(ctx, activeTimeout, &deadline, skip)
			}
			var w *httptest.ResponseRecorder
			if tc.workerFirst {
				// Обработчик держит назначение, но ждёт последний вопрос.
				// POST встаёт в очередь за ним до истечения таймера.
				var id string
				var err error
				races := assignmentRaces{ctx: db.ctx, pool: db.pool}
				races.queue(t, lockLastAnswer, p.id,
					func(ctx context.Context) { id, err = run(ctx) },
					func(ctx context.Context) { w = p.postContext(ctx, body) })
				if err != nil || id != p.id {
					t.Fatalf("обработчик не закрыл вопрос: %s, %v", id, err)
				}
			} else {
				// Часы вызываются после блокировок. Фоновая выборка уже
				// видит срок вопроса и должна пропустить занятую строку.
				called := false
				p.client.handler = portalPlayerRoutes(portalStore{db.pool}, pgAttemptStore{pool: db.pool, now: func() time.Time {
					called = true
					if id, err := run(db.ctx); err != nil || id != "" {
						t.Fatalf("обработчик не пропустил заблокированное назначение: %s, %v", id, err)
					}
					return p.now
				}})
				w = p.post(body)
				if !called {
					t.Fatal("обработчик не участвовал в проверке")
				}
				p.connect(db.pool, keepVariantOrder)
			}
			var events int64
			var confirmation *PortalPlayerConfirmation
			if tc.before {
				got := p.accept(t, step, key, w)
				confirmation = got.PortalPlayerConfirmation
				if got.State.TimeExpired == nil || *got.State.TimeExpired || *got.State.AnswerLocked || *got.State.AttemptsUsed != 1 {
					t.Fatal("ответ до границы должен быть принят без блокировки")
				}
				events = 1
				if id, err := run(db.ctx); err != nil || id != p.id {
					t.Fatalf("после принятия ответа не сработал таймер: %s, %v", id, err)
				}
			} else {
				checkPlayError(t, w, 409, errAssignmentRevision.testError)
			}
			if id, err := run(db.ctx); err != nil || id != "" {
				t.Fatalf("повторная обработка таймера: %s, %v", id, err)
			}
			p.now = deadline
			out := p.read(t)
			if out.State == nil || out.State.TimeExpired == nil || !*out.State.TimeExpired || !*out.State.AnswerLocked ||
				int64(*out.State.AttemptsUsed) != events || (out.State.Answer != nil) != tc.before {
				t.Fatal("истечение времени изменило принятый ответ или пропустило запоздалый")
			}
			if confirmation != nil {
				checkBuilderJSON(t, out.State.Answer, wrongChoice)
				p.replay(t, body, *confirmation)
			}
			storedAssignmentFixture{id: p.id, revision: start.Revision}.checkWrites(t, db.ctx, db.pool, events+1, events, events+1)
			checkAttemptRows(t, db.ctx, db.pool, `SELECT time_expired AND answer_locked AND attempts_used=$2
				AND (answer IS NOT NULL)=($2=1) AND (answered_at IS NULL OR answered_at<question_deadline)
				FROM test_assignment_answers WHERE assignment_id=$1 AND position=1`, p.id, events)
		})
	}
}

func (db portalPlayDB) rollback(t *testing.T) {
	for _, step := range []attemptCommand{{action: startAttempt}, answerStep(wrongChoice), finishStep(rightChoice)} {
		t.Run(string(step.action), func(t *testing.T) {
			s := storedSnapshot(t, 3)
			if step.action == finishAttempt {
				s = singleQuestionAssignment(t)
			}
			p := db.assign(t, s, assignmentPeriod{})
			if step.action != startAttempt {
				p.send(t, attemptCommand{action: startAttempt})
			}
			key, body := p.command(t, step)
			before := p.history(t)
			// На COMMIT уже записаны и вариант/ответ, и история, и команда.
			// Отложенный триггер отклоняет первую запись. Счётчик переживает откат.
			p.exec(t, `CREATE SEQUENCE play_commits;
				CREATE CONSTRAINT TRIGGER reject_play AFTER INSERT ON test_assignment_commands
				DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (nextval('play_commits')=1)
				EXECUTE FUNCTION testing_reject_change()`)
			t.Cleanup(func() { p.exec(t, "DROP TRIGGER reject_play ON test_assignment_commands; DROP SEQUENCE play_commits") })
			checkPlayError(t, p.post(body), 500, map[string]string{"error": "Internal Server Error"})
			if p.history(t) != before {
				t.Fatal("ошибка фиксации оставила частичное прохождение")
			}
			p.unchanged(t)
			got := p.accept(t, step, key, p.post(body))
			p.replay(t, body, *got.PortalPlayerConfirmation)
			checkAttemptRows(t, db.ctx, db.pool, `SELECT a.attempts_started=1 AND a.revision=$2 AND
				(SELECT last_value=2 FROM play_commits) AND
				(SELECT count(*)=$2-1 FROM test_assignment_commands WHERE assignment_id=$1) AND
				(SELECT count(*)=1 FROM test_assignment_attempts WHERE assignment_id=$1) AND
				(SELECT count(*)=$2-2 FROM test_assignment_answers b JOIN test_answer_attempts e
					ON e.assignment_answer_id=b.id WHERE b.assignment_id=$1)
				FROM test_assignments a WHERE a.id=$1`, p.id, got.Revision)
		})
	}
}
