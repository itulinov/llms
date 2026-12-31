package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func resultHandler(pool *pgxpool.Pool, store authStore) http.Handler {
	auth := &authService{store: store, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestResults(mux, auth, newAssignmentStore(pool))
	return auth.csrf(mux)
}

func TestResultReadRoutes(t *testing.T) {
	const attempts = "/" + answerID1 + "/attempts"
	const questions = attempts + "/" + answerID2 + "/questions"
	const events = questions + "/" + answerID3 + "/events"
	for _, path := range []string{
		testResultsPath, testResultsPath + "/" + answerID1,
		testResultsPath + attempts, testResultsPath + attempts + "/" + answerID2,
		testResultsPath + questions, testResultsPath + events,
	} {
		for _, tc := range []struct {
			cookie, role string
			status       int
		}{
			{"", "admin", 401},
			{"lms_portal_session", "admin", 401},
			{"lms_session", "employee", 403},
		} {
			r := httptest.NewRequest("GET", path, nil)
			if tc.cookie != "" {
				r.AddCookie(&http.Cookie{Name: tc.cookie, Value: strings.Repeat("A", 43)})
			}
			w := httptest.NewRecorder()
			resultHandler(nil, &fakeStore{u: user{Role: tc.role}}).ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s: ожидался отказ HTTP %d без кэширования, получен %d", path, tc.status, w.Code)
			}
		}
	}
	handler := resultHandler(nil, &fakeStore{u: user{Role: "admin"}})
	for _, tc := range []struct{ suffix, field string }{
		{"?outcome=unknown", "outcome"}, {"?limit=0", "pagination"},
		{"/bad", "id"}, {"/" + answerID1 + "?q=1", "q"},
		{"/bad/attempts", "id"}, {attempts + "?limit=101", "pagination"},
		{attempts + "?section_id=" + answerID2, "section_id"},
		{attempts + "/bad", "attempt_id"}, {attempts + "/" + answerID2 + "?offset=0", "offset"},
		{attempts + "/bad/questions", "attempt_id"},
		{questions + "?section_id=bad", "section_id"}, {questions + "?offset=-1", "pagination"},
		{questions + "/bad/events", "item_id"}, {events + "?section_id=" + answerID3, "section_id"},
		{events + "?limit=0", "pagination"}, {events + "?offset=2&offset=1", "offset"},
	} {
		w := questionRequest(handler, "GET", testResultsPath+tc.suffix, "")
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
}

type resultReader struct {
	questionAdmin
	ctx context.Context
}

func (c resultReader) page(t *testing.T, query string, total int64, count int) []resultListItem {
	t.Helper()
	w := c.request(c.ctx, "GET", testResultsPath+"?"+query, nil)
	page := questionResult[testPage[resultListItem]](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || page.Items == nil || page.Total != total || len(page.Items) != count {
		t.Fatalf("запрос %q: ожидалось %d из %d, получено %s", query, count, total, w.Body)
	}
	for i, row := range page.Items {
		if row.ServerTime.IsZero() || !row.ServerTime.Equal(page.Items[0].ServerTime) {
			t.Fatal("у страницы нет общего серверного времени")
		}
		if i > 0 {
			prev := page.Items[i-1]
			if row.FinishedAt.After(prev.FinishedAt) || row.FinishedAt.Equal(prev.FinishedAt) && row.ID >= prev.ID {
				t.Fatalf("нарушена сортировка результатов: %s", w.Body)
			}
		}
	}
	return page.Items
}

func (c resultReader) card(t *testing.T, id string) resultCard {
	t.Helper()
	w := c.request(c.ctx, "GET", testResultsPath+"/"+strings.ToUpper(id), nil)
	card := questionResult[resultCard](t, w, 200)
	checkBuilderJSON(t, card, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || card.ID != id || card.Revision < 1 || card.ServerTime.IsZero() {
		t.Fatalf("неполная или кэшируемая карточка результата: %s", w.Body)
	}
	return card
}

func (c resultReader) missing(t *testing.T, id string) {
	t.Helper()
	w := c.request(c.ctx, "GET", testResultsPath+"/"+id, nil)
	checkQuestionHTTPError(t, w, 404, "test_result_not_found", "id")
}

// Границу проверяем в одном запросе с часами PostgreSQL, без ожидания
// между записью результата и чтением, которое сдвинуло бы время проверки.
func testResultValidity(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	checkAttemptRows(t, ctx, pool, `SELECT bool_and((`+resultValiditySQL+`) = expected)
		FROM (VALUES
			(NULL::timestamptz, NULL::timestamptz, 'current'),
			(statement_timestamp()+interval '1 microsecond', NULL, 'current'),
			(statement_timestamp(), NULL, 'expired'),
			(statement_timestamp()-interval '1 microsecond', NULL, 'expired'),
			(statement_timestamp(), statement_timestamp(), 'invalidated'),
			(NULL, statement_timestamp(), 'invalidated')
		) v(valid_until,invalidated_at,expected)`)
}

// Назначения созданы до начала теста. После запуска работаем через команды
// Portal с управляемым временем, включая окончательный зачёт движком.
func startResultPlayer(t *testing.T, f portalReadFixture, v testPublication, at time.Time) *portalPlaySession {
	t.Helper()
	a := f.assign(t, v, at.Add(-time.Hour))
	p := &portalPlaySession{portalReadFixture: f}
	p.open(t, a.id)
	p.now = at
	p.send(t, attemptCommand{action: startAttempt})
	return p
}

func testPostgresResultsRead(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	_, admin := questionAdmins(t, ctx, pool)
	admin.handler = resultHandler(pool, pgAuthStore{pool})
	c := resultReader{admin, ctx}
	f := newPortalReader(t, ctx, pool)
	start := f.now.Add(-7 * 24 * time.Hour)
	end := start.Add(8 * time.Second)
	s := singleQuestionAssignment(t)
	s.Test.Name, s.Test.Code = "Охрана труда", ptr("ТБ%_1")
	days := 30
	s.Test.ResultValidityDays = &days
	s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
	s.Test.Data.Instructions = "Внутренняя инструкция"
	s.Sections[0].Items[0].Question.Content = ptr("Секретная формулировка")
	v := f.publish(t, s, 1)

	t.Run("Validity", func(t *testing.T) { testResultValidity(t, ctx, pool) })
	t.Run("Incomplete", func(t *testing.T) {
		c.missing(t, answerID1)
		for _, status := range []string{"assigned", "expired", "cancelled"} {
			a := f.assign(t, v, start)
			if status != "assigned" {
				f.exec(t, "UPDATE test_assignments SET status=$2, finished_at=now() WHERE id=$1", a.id, status)
			}
			c.missing(t, a.id)
		}
		c.page(t, "", 0, 0)
	})

	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Верфь')")
	sub := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Сборочный цех',$1)", org)
	pos := f.insert(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Механик',$1,$2)", sub, f.owner)
	f.exec(t, "UPDATE collaborators SET lastname='Соколова',firstname='Ирина' WHERE id=$1", f.owner)
	best := startResultPlayer(t, f, v, start)
	firstID := best.out.AttemptID
	c.missing(t, best.id)
	best.now = start.Add(2*time.Second + time.Microsecond)
	firstEnd := best.now
	best.send(t, finishStep(rightChoice))
	c.missing(t, best.id)
	c.page(t, "", 0, 0)
	best.now = start.Add(3 * time.Second)
	best.send(t, attemptCommand{action: nextAttempt})
	best.now = end
	done := best.send(t, finishStep(wrongChoice))

	f.exec(t, "UPDATE collaborators SET lastname='Новая фамилия',is_dismiss=true WHERE id=$1", f.owner)
	f.exec(t, "UPDATE positions SET name='Новая должность' WHERE id=$1", pos)
	f.exec(t, "UPDATE subdivisions SET name='Новый цех' WHERE id=$1", sub)
	f.exec(t, "UPDATE orgs SET name='Новая организация' WHERE id=$1", org)
	f.exec(t, "UPDATE tests SET name='Новый тест', code='НОВЫЙ-КОД', status='closed' WHERE id=$1", v.TestID)
	t.Run("Snapshot", func(t *testing.T) {
		card := c.card(t, best.id)
		until := firstEnd.Add(30 * 24 * time.Hour)
		if card.CollaboratorID != f.owner || card.CollaboratorFullname != "Соколова Ирина" ||
			card.PositionID == nil || *card.PositionID != pos || card.PositionName == nil || *card.PositionName != "Механик" ||
			card.SubdivisionID == nil || *card.SubdivisionID != sub || card.SubdivisionName == nil || *card.SubdivisionName != "Сборочный цех" ||
			card.OrgID == nil || *card.OrgID != org || card.OrgName == nil || *card.OrgName != "Верфь" ||
			card.TestID != v.TestID || card.TestName != s.Test.Name || card.TestCode == nil || *card.TestCode != *s.Test.Code ||
			card.TestVersionID != v.ID || card.Version != 1 || card.SourceType != "manual" || card.Revision != done.Revision ||
			!card.AssignedAt.Equal(start.Add(-time.Hour)) || !card.StartedAt.Equal(start) || !card.FinishedAt.Equal(end) {
			t.Fatalf("потеряны снимок или даты назначения: %s", builderJSON(t, card))
		}
		if card.ResultPolicy != "best" || card.CreditedAttemptID != firstID || card.CreditedAttemptNumber != 1 ||
			card.AttemptsStarted != 2 || !card.CreditedStartedAt.Equal(start) || !card.CreditedFinishedAt.Equal(firstEnd) ||
			card.DurationSeconds != "2.000001" || card.FinishReason != attemptSubmitted || card.Score != "99999999.9999" ||
			card.MaxScore != card.Score || card.ScorePercent != "100.00" || card.IsPassed == nil || !*card.IsPassed ||
			card.Grade == nil || *card.Grade != "Зачёт" || card.Validity != "current" || !sameAttemptTime(card.ValidUntil, &until) {
			t.Fatalf("неверные показатели первой попытки: %s", builderJSON(t, card))
		}
	})

	peer := f
	peer.client, peer.owner = f.portalEmployee(t, "reader.peer")
	peer.client.handler = f.client.handler
	second := singleQuestionAssignment(t)
	second.Test.Name, second.Test.Code = "Охрана оборудования", ptr("ТБXX1")
	second.Test.Data.Attempts.ResultPolicy, second.Test.Data.Attempts.Limit = "last", 1
	one := 1
	second.Test.ResultValidityDays = &one
	v2 := peer.publish(t, second, 2)
	expired := startResultPlayer(t, peer, v2, start)
	expired.now = end
	expired.send(t, finishStep(wrongChoice))

	invalid := startResultPlayer(t, peer, v2, start)
	invalid.now = end.Add(-time.Microsecond)
	saved := invalid.send(t, finishStep(rightChoice))
	f.exec(t, `WITH changed AS (
		UPDATE test_assignments SET invalidated_at=clock_timestamp(), invalidated_by=(SELECT id FROM accounts WHERE login='bank.editor'),
			invalidation_reason='Дублирование выдачи' WHERE id=$1
		RETURNING id, invalidated_by, revision, invalidation_reason
	) INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,idempotency_key,
			request_hash,assignment_id,accepted_revision,created_count,data)
		SELECT 'invalidate', u.id, u.login, gen_random_uuid(), sha256('invalidate'), a.id, a.revision, 0,
			jsonb_build_object('schema_version',1,'reason',a.invalidation_reason)
		FROM changed a JOIN accounts u ON u.id=a.invalidated_by`, invalid.id)

	peer.testID = f.insert(t, "INSERT INTO tests(name) VALUES ('Другой тест')")
	diagnosis := singleQuestionAssignment(t)
	diagnosis.Test.Name, diagnosis.Test.Code, diagnosis.Test.ResultValidityDays = "Вводный", nil, nil
	diagnosis.Test.Data.PassingMode, diagnosis.Test.Data.RequireAllSections, diagnosis.Test.PassingPercent = "none", false, nil
	diagnosis.Test.Data.GradingScale = testGradingScale{Boundaries: []testGradeBoundary{}}
	diagnosis.Test.Data.Attempts.Limit = 1
	diag := startResultPlayer(t, peer, peer.publish(t, diagnosis, 1), start)
	diag.now = end.Add(time.Microsecond)
	diag.send(t, finishStep(wrongChoice))
	f.exec(t, "UPDATE accounts SET login='renamed.editor' WHERE login='bank.editor'")

	before := publishedHistory(t, ctx, pool, v)
	t.Run("Outcomes", func(t *testing.T) {
		failed := c.card(t, expired.id)
		if failed.Validity != "expired" || failed.ValidUntil == nil || !failed.ValidUntil.Before(failed.ServerTime) ||
			failed.ResultPolicy != "last" || failed.IsPassed == nil || *failed.IsPassed || failed.Score != "0.0000" ||
			failed.InvalidatedBy != nil || failed.Version != 2 || failed.TestName != second.Test.Name {
			t.Fatalf("неверный истёкший результат: %s", builderJSON(t, failed))
		}
		d := c.card(t, diag.id)
		if d.Validity != "current" || d.ValidUntil != nil || d.IsPassed != nil || d.Grade != nil ||
			d.PositionID != nil || d.SubdivisionID != nil || d.OrgID != nil || d.TestCode != nil {
			t.Fatalf("неверный диагностический результат: %s", builderJSON(t, d))
		}
		got := c.card(t, invalid.id)
		if got.Validity != "invalidated" || got.InvalidatedAt == nil || got.ValidUntil == nil ||
			!got.ValidUntil.Before(*got.InvalidatedAt) || got.InvalidatedBy == nil || got.InvalidatedByLogin == nil ||
			*got.InvalidatedByLogin != "bank.editor" || got.InvalidationReason == nil || *got.InvalidationReason != "Дублирование выдачи" ||
			got.IsPassed == nil || !*got.IsPassed || got.Revision != saved.Revision+1 || got.Score != "99999999.9999" {
			t.Fatalf("потеряны итог или сведения об аннулировании: %s", builderJSON(t, got))
		}
	})
	t.Run("Pages", func(t *testing.T) {
		rows := c.page(t, "", 4, 4)
		if rows[0].ID != diag.id || rows[3].ID != invalid.id || !rows[1].FinishedAt.Equal(rows[2].FinishedAt) {
			t.Fatal("нарушен порядок дат окончательного завершения")
		}
		for i, row := range rows {
			got := c.page(t, "limit=1&offset="+strconv.Itoa(i), 4, 1)
			if got[0].ID != row.ID {
				t.Fatal("при совпадении дат изменился порядок записей")
			}
			card := c.card(t, row.ID)
			if card.ServerTime.Before(row.ServerTime) {
				t.Fatal("время карточки раньше времени списка")
			}
			card.ServerTime = row.ServerTime
			if !reflect.DeepEqual(card.resultListItem, row) {
				t.Fatalf("список и карточка расходятся для %s", row.ID)
			}
		}
		c.page(t, "offset=4", 4, 0)
		c.page(t, "outcome=passed&offset=5", 2, 0)
	})
	t.Run("Filters", func(t *testing.T) {
		at := url.QueryEscape(end.Format(time.RFC3339Nano))
		for query, count := range map[string]int{
			"collaborator_id=" + f.owner: 1, "test_id=" + v.TestID: 3, "test_version_id=" + v2.ID: 2,
			"org_id=" + org: 1, "subdivision_id=" + sub: 1, "org_id=" + answerID1: 0,
			"test_id=" + v.TestID + "&collaborator_id=" + peer.owner + "&test_version_id=" + v.ID: 0,
			"outcome=passed": 2, "outcome=failed": 1, "outcome=diagnostic": 1,
			"validity=current": 2, "validity=expired": 1, "validity=invalidated": 1,
			"finished_from=" + at: 3, "finished_to=" + at: 3, "finished_from=" + at + "&finished_to=" + at: 2,
		} {
			c.page(t, query, int64(count), count)
		}
		for query, id := range map[string]string{
			"outcome=diagnostic&validity=current":                                              diag.id,
			"outcome=passed&validity=invalidated":                                              invalid.id,
			"outcome=failed&validity=expired&test_version_id=" + v2.ID:                         expired.id,
			"outcome=passed&org_id=" + org + "&subdivision_id=" + sub + "&finished_from=" + at: best.id,
		} {
			if row := c.page(t, query, 1, 1)[0]; row.ID != id {
				t.Fatalf("фильтр %s выбрал %s вместо %s", query, row.ID, id)
			}
		}
	})
	t.Run("Search", func(t *testing.T) {
		for q, count := range map[string]int{
			"соколова ИРИНА": 1, "вЕрФь": 1, "сборочный": 1, "механик": 1, "охрана": 3, "ТБ%_1": 1,
			"зачёт": 2, "99999999,9999": 4, "100.00": 2, "2,000001": 1,
			"диагностический": 1, "аннулирован": 1, "срок истёк": 1,
			"новая фамилия": 0, "новый цех": 0, "новая организация": 0, "новая должность": 0,
			"новый тест": 0, "новый-код": 0, "секретная формулировка": 0, "внутренняя инструкция": 0,
			"Дублирование выдачи": 0, "reader.peer": 0, "unused": 0, "option_id": 0, answerID1: 0, v.ID: 0,
		} {
			c.page(t, "q="+url.QueryEscape(q), int64(count), count)
		}
	})
	if before != publishedHistory(t, ctx, pool, v) {
		t.Fatal("чтение результатов изменило историю прохождения")
	}
	t.Run("RoundedScore", func(t *testing.T) {
		// Снимок 1/1 не содержит настроек повторных попыток. В нём
		// 74,999% округляются до 75,00%, но порог 75% не достигнут.
		old := storedSnapshot(t, 1)
		old.Sections = old.Sections[:1]
		old.Sections[0].Data.Navigation = testNavigationOverrides{}
		threshold := testNumber("75")
		old.Test.PassingPercent, old.Test.Data.RequireAllSections = &threshold, false
		for i, cost := range []testNumber{"7.4999", "1.5", "1.0001"} {
			item := &old.Sections[0].Items[i]
			item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
		}
		version := peer.publish(t, old, 2)
		player := startResultPlayer(t, peer, version, start)
		player.now = end
		player.send(t, finishStep(rightChoice))
		card := c.card(t, player.id)
		if card.ResultPolicy != "best" || card.IsPassed == nil || *card.IsPassed ||
			card.Score != "7.4999" || card.MaxScore != "10.0000" || card.ScorePercent != "75.00" {
			t.Fatalf("изменился сохранённый итог: %s", builderJSON(t, card))
		}
		c.page(t, "test_version_id="+version.ID+"&outcome=failed", 1, 1)
	})
}
