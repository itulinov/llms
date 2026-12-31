package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Каждый сценарий верхнего уровня получает собственный срок и БД.
// Для переходов со старых схем тест сам применяет нужные миграции.
func testPostgresResults(t *testing.T, raw string) {
	type check func(*testing.T, context.Context, *pgxpool.Pool)
	withDB := func(open func(*testing.T, context.Context, string) *pgxpool.Pool, run check) func(*testing.T) {
		return func(t *testing.T) {
			ctx := postgresTestContext(t)
			run(t, ctx, open(t, ctx, raw))
		}
	}
	t.Run("Upgrade015", withDB(newEmptyTestDatabase, testResultsUpgrade))
	t.Run("Read", withDB(newTestDatabase, testPostgresResultsRead))
	t.Run("Attempts", withDB(newTestDatabase, testPostgresResultAttempts))
	t.Run("Sections", withDB(newTestDatabase, testPostgresResultSections))
	t.Run("Protocol", withDB(newTestDatabase, testPostgresResultProtocol))
	t.Run("Events", func(t *testing.T) {
		withDB(newTestDatabase, testPostgresResultEvents)(t)
		t.Run("Legacy", withDB(newEmptyTestDatabase, testResultLegacyEvents))
	})
	t.Run("Legacy", withDB(newEmptyTestDatabase, testPostgresResultLegacy))
	t.Run("Invalidate", withDB(newTestDatabase, testPostgresResultInvalidate))
	t.Run("Portal", func(t *testing.T) {
		withDB(newTestDatabase, testPostgresPortalResults)(t)
		t.Run("Legacy", withDB(newEmptyTestDatabase, testLegacyPortalResults))
	})
	t.Run("Security", withDB(newTestDatabase, testPostgresResultSecurity))
	t.Run("Concurrency", withDB(newTestDatabase, testPostgresResultConcurrency))
	t.Run("Locks", withDB(newTestDatabase, testPostgresResultLocks))
	t.Run("Rollback", withDB(newTestDatabase, testPostgresResultRollback))
	t.Run("README", withDB(newTestDatabase, testPostgresResultsREADME))
}

// После повторной отправки первого finish и конфликта из test-player
// обе попытки должны совпасть с историей test-attempt. В разбор Portal
// входит только первая, хотя последней завершилась вторая.
func testPostgresResultsREADME(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	p := db.readmePlayer(t, false)
	e := readResultExamples(t)
	examples := readmeTestExamples(t, "test-attempt", "history", "result")
	var history []struct {
		RunNumber int `json:"run_number"`
		resultEvent
	}
	var want struct {
		resultCard
		Data attemptData `json:"data"`
	}
	if err := json.Unmarshal(examples["history"], &history); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(examples["result"], &want); err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || want.AttemptsStarted != 2 || want.CreditedAttemptNumber != 1 || len(want.Data.Results) != 1 {
		t.Fatal("в README ожидаются две попытки и один раздел первой засчитанной попытки")
	}

	list := c.page(t, "outcome=passed&validity=current&limit=50&offset=0", e.list.Total, 1)
	card := c.card(t, p.id)
	attempts := c.attempts(t, p.id, "", e.attempts.Total, 2)
	// Времена прохождения задаёт сценарий test-player. Только server_time
	// и UUID созданных на стенде строк отличаются от примеров.
	ids := strings.NewReplacer(e.card.ID, p.id, e.card.CollaboratorID, p.owner,
		e.card.TestID, p.testID, e.card.TestVersionID, card.TestVersionID,
		e.attempts.Items[0].ID, attempts[0].ID, e.attempts.Items[1].ID, attempts[1].ID)
	check := func(got, expected any) {
		t.Helper()
		checkBuilderJSON(t, got, ids.Replace(string(builderJSON(t, expected))))
	}
	e.list.Items[0].ServerTime, e.card.ServerTime = list[0].ServerTime, card.ServerTime
	check(list, e.list.Items)
	check(card, e.card)
	check(attempts, e.attempts.Items)
	section := "?section_id=" + e.sections.Sections[0].SectionID
	if card.CreditedAttemptID != attempts[0].ID || card.CreditedAttemptNumber != want.CreditedAttemptNumber ||
		card.AttemptsStarted != want.AttemptsStarted || !card.FinishedAt.Equal(want.FinishedAt) ||
		card.Score != want.Score || card.MaxScore != want.MaxScore || card.ScorePercent != want.ScorePercent ||
		!reflect.DeepEqual(card.IsPassed, want.IsPassed) || !sameAttemptTime(card.ValidUntil, want.ValidUntil) {
		t.Fatalf("карточка не совпадает с test-attempt result: %s", builderJSON(t, card))
	}
	for i, row := range attempts {
		if row.AttemptNumber != history[i].RunNumber || row.IsCredited != (row.AttemptNumber == want.CreditedAttemptNumber) {
			t.Fatalf("неверный номер или зачёт попытки %d", i+1)
		}
		q := c.questions(t, p.id, row.ID, section, e.protocol.Total, 1)[0]
		event := c.events(t, eventPath(p.id, row.ID, q.ItemID), e.events.Total, 1)[0]
		expected := history[i].resultEvent
		if event.SequenceNumber != expected.SequenceNumber || event.EventType != expected.EventType ||
			!reflect.DeepEqual(event.AttemptNumber, expected.AttemptNumber) {
			t.Fatalf("неверный тип или номер события в попытке %d", row.AttemptNumber)
		}
		checkLastEvent(t, expected, q)
		checkLastEvent(t, event, q)
		if !row.IsCredited {
			continue
		}
		detail := c.attempt(t, row)
		if len(detail.Sections) != 1 || !reflect.DeepEqual(detail.Sections[0].attemptSectionResult, want.Data.Results[0]) {
			t.Fatalf("итог раздела не совпадает с test-attempt result: %+v", detail.Sections)
		}
		check(detail, e.sections)
		// pgx читает timestamptz в часовом поясе процесса.
		q.StartedAt = attemptDeadlineTime(q.StartedAt)
		q.QuestionDeadline = attemptDeadlineTime(q.QuestionDeadline)
		q.AnsweredAt = attemptDeadlineTime(q.AnsweredAt)
		event.AnsweredAt = attemptDeadlineTime(event.AnsweredAt)
		check(q, e.protocol.Items[0])
		check(event, e.events.Items[0])
	}
	checkPlayError(t, p.getResult("/review"+section), 200, e.review)
	checkPlayError(t, p.getResult("/attempts"), 200, e.portalAttempts)
	w := p.getResult("")
	checkPlayError(t, w, 200, e.portal)
	result := questionResult[portalResult](t, w, 200)
	credit := p.out.CreditedResult
	if result.Summary == nil || credit == nil || result.Summary.CreditedAttemptNumber != credit.AttemptNumber ||
		!reflect.DeepEqual(result.Summary.playerTotals, credit.playerTotals) || !result.Summary.FinishedAt.Equal(want.FinishedAt) {
		t.Fatal("повторно открытый результат Portal отличается от итога test-player")
	}
	t.Run("Invalidate", func(t *testing.T) {
		before := preservedOnInvalidate(t, ctx, pool, p.id)
		post := func(key string) *httptest.ResponseRecorder {
			return c.requestWithKey(ctx, "POST", testResultsPath+"/"+p.id+"/invalidate", e.invalidate, key)
		}
		receipt := checkAssignmentChange(t, post(resultREADMEKey), p.id, card.Revision+1)
		e.confirmation.OperationID = receipt.OperationID
		check(receipt, e.confirmation)
		checkPlayError(t, post(resultREADMEKey), 200, receipt)
		checkPlayError(t, post(answerID2), 409, e.conflict)
		checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND bool_and(id=$2 AND accepted_revision=$3
			AND data->>'reason'=($4::jsonb->>'reason')) FROM test_assignment_operations
			WHERE assignment_id=$1 AND action='invalidate'`, p.id, receipt.OperationID, receipt.Revision, e.invalidate)
		if preservedOnInvalidate(t, ctx, pool, p.id) != before {
			t.Fatal("аннулирование из README изменило показатели или историю прохождения")
		}
		checkPlayError(t, p.getResult(""), 200, e.invalidated)
		checkPlayError(t, p.getResult("/attempts"), 404, errResultMissing)
		checkPlayError(t, p.getResult("/review"), 404, errResultMissing)
	})
	t.Run("Hidden", func(t *testing.T) {
		hidden := db.readmePlayer(t, true)
		checkPlayError(t, hidden.getResult(""), 200, e.hidden)
		checkPlayError(t, hidden.getResult("/attempts"), 404, errResultMissing)
		checkPlayError(t, hidden.getResult("/review"), 404, errResultMissing)
	})
}

// Зачтена первая попытка, последняя завершена с другим ответом.
// Сохраняем тело последней команды для повтора после аннулирования.
func completedResult(t *testing.T, db portalPlayDB) (*portalPlaySession, []byte) {
	t.Helper()
	s := singleQuestionAssignment(t)
	// Статистика объединяет одинаковые вопросы даже из разных тестов.
	item := &s.Sections[0].Items[0]
	item.QuestionID = creationID("question", t.Name(), "results").String()
	item.Question.ID = item.QuestionID
	s.Test.Data.Attempts = &testAttempts{Limit: 2, AllowAfterPass: true, ResultPolicy: "best"}
	p := db.assign(t, s, assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, finishStep(rightChoice))
	p.send(t, attemptCommand{action: nextAttempt})
	step := finishStep(wrongChoice)
	key, body := p.command(t, step)
	p.accept(t, step, key, p.post(body))
	checkAttemptRows(t, db.ctx, db.pool, `SELECT attempts_started=2 AND credited_attempt_number=1
		AND score=max_score AND is_passed FROM v_test_results WHERE id=$1`, p.id)
	return p, body
}

func testPostgresResultSecurity(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	races := assignmentRaces{ctx: ctx, pool: pool}
	t.Run("Access", func(t *testing.T) {
		p, body := completedResult(t, db)
		other := *p
		other.client, _ = p.portalEmployee(t, "other.owner")
		other.client.handler = p.client.handler
		second := *p
		second.client = p.portalSession(t, p.owner, p.client.login)
		second.client.handler = p.client.handler
		before := races.history(t)
		other.noResult(t)
		other.id = answerID1
		other.noResult(t)
		if p.logout(ctx).Code != 204 {
			t.Fatal("не удалось отозвать первую сессию сотрудника")
		}
		unauthorized := map[string]string{"error": "Unauthorized"}
		for _, suffix := range []string{"", "/attempts", "/review"} {
			checkPlayError(t, p.getResult(suffix), 401, unauthorized)
			w := second.getResult(suffix)
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("вторая сессия потеряла доступ к результату %q или разрешено кэширование", suffix)
			}
			review := suffix == "/review"
			checkPlayerSecrets(t, w.Body.Bytes(), review, review)
		}
		for _, request := range [][]byte{[]byte(playerStateBody), body} {
			checkPlayError(t, p.post(request), 401, unauthorized)
		}
		portal := c
		portal.cookie = second.client.cookie
		checkPlayError(t, portal.invalidate(t, p.id, p.id, p.out.Revision, "Причина"), 401, unauthorized)
		path := testResultsPath + "/" + p.id
		checkPlayError(t, portal.request(ctx, "GET", path+"/attempts", nil), 401, unauthorized)
		input := builderJSON(t, resultInvalidateInput{Revision: p.out.Revision, Reason: "Причина"})
		req := publishRequest(path+"/invalidate", string(input), p.id)
		req.AddCookie(c.cookie)
		req.Header.Set("Origin", "https://other.invalid")
		w := httptest.NewRecorder()
		c.handler.ServeHTTP(w, req.WithContext(ctx))
		checkPlayError(t, w, 403, map[string]string{"error": "Forbidden"})
		if races.history(t) != before {
			t.Fatal("чтение или запрос без доступа изменил результат, историю или журнал")
		}
	})
	t.Run("AdminRead", func(t *testing.T) { testResultAdminRead(t, c, db) })
	t.Run("Views", func(t *testing.T) {
		p, _ := completedResult(t, db)
		// Второе назначение того же теста оставляет в статистике один
		// неверный ответ после исключения первого, успешного результата.
		in := assignmentReassignInput{Revision: p.out.Revision, assignmentVersion: p.version}
		created := assignmentAccepted(t, assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, in)(ctx))
		peer := *p
		peer.open(t, created.AssignmentID)
		peer.send(t, attemptCommand{action: startAttempt})
		peer.send(t, finishStep(wrongChoice))
		peer.send(t, attemptCommand{action: finalizeAssignment})
		before := preservedOnInvalidate(t, ctx, pool, p.id)
		peerBefore := preservedOnInvalidate(t, ctx, pool, peer.id)
		checkViews := func(invalidated bool, issued, correct int) {
			t.Helper()
			checkAttemptRows(t, ctx, pool, `SELECT a.status='completed' AND a.is_invalidated=$2
				AND a.credited_attempt_number=1 AND a.score=a.max_score AND a.is_passed
				AND (SELECT count(*)=2 AND count(*) FILTER (WHERE is_credited AND id=a.credited_attempt_id)=1
					FROM v_test_assignment_attempts WHERE assignment_id=a.id)
				AND (EXISTS (SELECT FROM v_test_results WHERE id=a.id))<>$2
				AND EXISTS (SELECT FROM v_test_results WHERE id=$3 AND NOT is_passed)
				AND s.issued_count=$4 AND s.opened_count=$4 AND s.answered_count=$4 AND s.correct_count=$5
				FROM v_test_assignments a JOIN test_assignment_answers b ON b.attempt_id=a.credited_attempt_id
				JOIN v_test_question_statistics s USING (question_id,question_revision) WHERE a.id=$1`,
				p.id, invalidated, peer.id, issued, correct)
		}
		checkViews(false, 2, 1)
		checkAssignmentChange(t, c.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка выдачи"), p.id, p.out.Revision+1)
		checkViews(true, 1, 0)
		if preservedOnInvalidate(t, ctx, pool, p.id) != before || preservedOnInvalidate(t, ctx, pool, peer.id) != peerBefore {
			t.Fatal("изменились показатели или история одного из двух назначений")
		}
	})
}

// Останавливаем аннулирование между UPDATE назначения и INSERT журнала.
// Пока запись ждёт, Admin должен видеть прежнюю карточку и только выдачу.
func testResultAdminRead(t *testing.T, c resultReader, db portalPlayDB) {
	p, _ := completedResult(t, db)
	before := preservedOnInvalidate(t, db.ctx, db.pool, p.id)
	ctx, cancel := context.WithTimeout(db.ctx, 10*time.Second)
	defer cancel()
	c.ctx = ctx
	history := func() assignmentHistoryPage {
		t.Helper()
		w := db.admin.request(ctx, "GET", testAssignmentsPath+"/"+p.id+"/history", nil)
		return questionResult[assignmentHistoryPage](t, w, 200)
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "LOCK TABLE test_assignment_operations IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	post := c.invalidateRequest(t, p.id, p.id, p.out.Revision, raceReason)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- post(ctx) }()
	waitForBlockedRequests(t, ctx, tx, done, 1)
	card, page := c.card(t, p.id), history()
	if card.Revision != p.out.Revision || card.Validity != "current" || card.InvalidatedAt != nil ||
		card.InvalidationReason != nil || card.InvalidatedBy != nil || card.InvalidatedByLogin != nil ||
		page.LegacyInvalidation != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].Action != "create" {
		t.Fatal("Admin получил незавершённое аннулирование")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-done:
		saved := p.checkInvalidated(t, c, w, before)
		after, log := c.card(t, p.id), history()
		if after.Revision != saved.Revision || after.Validity != "invalidated" || after.InvalidatedAt == nil ||
			after.CreditedAttemptID != card.CreditedAttemptID || after.Score != card.Score ||
			log.LegacyInvalidation != nil || log.Total != 2 || len(log.Items) != 2 ||
			log.Items[0].OperationID != saved.OperationID || !log.Items[0].CreatedAt.Equal(*after.InvalidatedAt) ||
			log.Items[1].OperationID != page.Items[0].OperationID {
			t.Fatal("после фиксации карточка и история не соответствуют подтверждению")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
