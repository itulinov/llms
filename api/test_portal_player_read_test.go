package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func portalPlayerHandler(store authStore, pool *pgxpool.Pool) http.Handler {
	return portalPlayerRoutes(store, pgAttemptStore{pool: pool})
}

func portalPlayerRoutes(store authStore, attempts pgAttemptStore) http.Handler {
	portal := &authService{portal: true, store: store, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	assignments := newAssignmentStore(attempts.pool)
	registerSelfAssignments(mux, portal, assignments)
	registerPortalPlayerRead(mux, portal, assignments)
	registerPortalPlayer(mux, portal, attempts)
	registerPortalResults(mux, portal, assignments)
	return portal.csrf(mux)
}

func TestPortalPlayerReadRoutes(t *testing.T) {
	handler := portalPlayerHandler(&fakeStore{u: user{ID: answerID1}}, nil)
	for _, path := range []string{portalPlayerPath, portalPlayerPath + "/" + answerID1} {
		for _, cookie := range []string{"", "lms_session"} {
			r := httptest.NewRequest("GET", path, nil)
			if cookie != "" {
				r.AddCookie(&http.Cookie{Name: cookie, Value: strings.Repeat("A", 43)})
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != 401 {
				t.Fatalf("%s без сессии Portal: HTTP %d", path, w.Code)
			}
		}
	}
	client := questionAdmin{handler: handler, cookie: &http.Cookie{Name: "lms_portal_session", Value: strings.Repeat("A", 43)}}
	for _, tc := range []struct{ suffix, field string }{
		{"/bad", "id"}, {"?limit=0", "pagination"}, {"?limit=101", "pagination"},
		{"?offset=-1", "pagination"}, {"?offset=x", "pagination"},
	} {
		w := client.request(context.Background(), "GET", portalPlayerPath+tc.suffix, nil)
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
}

func TestPortalPlayerLegacyInstruction(t *testing.T) {
	s := singleQuestionAssignment(t)
	row := assignmentReadRow{Active: true, Legacy: true}
	row.Status, row.AttemptsStarted = "in_progress", 1
	row.fillProgress(s, attemptStartTime)
	item, in := row.portalItem(), row.portalInstruction(s)
	if !item.CanContinue || item.CanFinalize || item.CanStartNextAttempt || item.AttemptsRemaining != 0 ||
		item.AttemptsLimit != 1 || in.Attempts.Limit != 1 || s.Test.Data.Attempts.Limit != 3 {
		t.Fatal("для перенесённой попытки нужен единичный лимит без изменения публикации")
	}
}

func TestPortalPlayerUnavailablePublication(t *testing.T) {
	s := singleQuestionAssignment(t)
	s.Test.Data.Attempts.Limit = 1
	for _, status := range []string{"in_progress", "completed", "cancelled"} {
		var row assignmentReadRow
		row.Status, row.AttemptsStarted, row.NextAttemptAt = status, 2, &attemptStartTime
		row.fillProgress(s, attemptStartTime)
		item := row.portalItem()
		if item.AttemptsLimit != 2 || item.AttemptsRemaining != 0 || item.NextAttemptAt != nil ||
			item.CanStart || item.CanContinue || item.CanStartNextAttempt || item.CanFinalize {
			t.Fatalf("некорректные счётчики или действия при %s: %+v", status, item)
		}
	}
}

type portalReadFixture struct {
	recipientFixture
	client questionAdmin
	owner  string
	now    time.Time
}

func newPortalReader(t *testing.T, ctx context.Context, pool *pgxpool.Pool) portalReadFixture {
	t.Helper()
	f := portalReadFixture{recipientFixture: recipientFixture{ctx: ctx, pool: pool}}
	f.client, f.owner = f.portalEmployee(t, creationID("portal", t.Name(), "read").String())
	f.client.handler = portalPlayerHandler(portalStore{pool}, pool)
	f.testID = f.insert(t, "INSERT INTO tests(name,status) VALUES ('Изменённая карточка','closed')")
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&f.now); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.UTC()
	return f
}

func (f portalReadFixture) publish(t *testing.T, s *testSnapshot, version int) testPublication {
	t.Helper()
	s.Test.ID = f.testID
	id := f.insert(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT $1,$2,$3,id,login,$4 FROM accounts WHERE login='bank.author'`,
		f.testID, version, s.Test.Revision, builderJSON(t, s))
	return testPublication{ID: id, TestID: f.testID, Version: version}
}

func (f portalReadFixture) assign(t *testing.T, v testPublication, at time.Time) storedAssignmentFixture {
	t.Helper()
	id := f.insert(t, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
		creation_method,assigned_by,assigned_at,assignment_key)
		SELECT test_id,id,$2,'manual','manual',published_by,$3,gen_random_uuid()::text FROM test_versions WHERE id=$1`,
		v.ID, f.owner, at)
	return storedAssignmentFixture{id: id, owner: f.owner, revision: 1}
}

func (f portalReadFixture) page(t *testing.T, query string, total int64, count int) []portalPlayerListItem {
	t.Helper()
	w := f.client.request(f.ctx, "GET", portalPlayerPath+query, nil)
	page := questionResult[portalPlayerList](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || page.Total != total || page.Items == nil || len(page.Items) != count {
		t.Fatalf("неверная страница %q: %s", query, w.Body)
	}
	for _, row := range page.Items {
		if row.ServerTime.IsZero() || !row.ServerTime.Equal(page.Items[0].ServerTime) {
			t.Fatal("у страницы нет общего серверного времени")
		}
	}
	return page.Items
}

func (f portalReadFixture) detail(t *testing.T, row portalPlayerListItem) portalPlayerDetail {
	t.Helper()
	w := f.client.request(f.ctx, "GET", portalPlayerPath+"/"+strings.ToUpper(row.ID), nil)
	got := questionResult[portalPlayerDetail](t, w, 200)
	// Лишние поля, включая вопросы, ответы и результаты, не пройдут сравнение.
	checkBuilderJSON(t, got, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || got.Revision < 1 || got.ServerTime.Before(row.ServerTime) {
		t.Fatalf("нет защиты от кэширования, редакции или серверного времени: %s", w.Body)
	}
	row.ServerTime = got.ServerTime
	if !reflect.DeepEqual(got.portalPlayerListItem, row) {
		t.Fatalf("инструкция расходится со списком: %+v, %+v", got.portalPlayerListItem, row)
	}
	return got
}

func testPostgresPortalPlayerRead(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	questionAdmins(t, ctx, pool)
	t.Run("Periods", func(t *testing.T) { newPortalReader(t, ctx, pool).periods(t) })
	t.Run("Progress", func(t *testing.T) { testPortalReadProgress(t, ctx, pool) })
	t.Run("Damaged", func(t *testing.T) { newPortalReader(t, ctx, pool).damaged(t) })
	t.Run("ReadFailure", func(t *testing.T) { newPortalReader(t, ctx, pool).readFailure(t) })
	t.Run("Personal", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		f.page(t, "", 0, 0)
		other, otherID := f.portalEmployee(t, "other.reader")
		other.handler = f.client.handler
		one := variantSnapshot(t)
		one.Test.Name = "Первое издание"
		first := f.publish(t, one, 1)
		a := f.assign(t, first, f.now.Add(-time.Hour))
		two := storedSnapshot(t, 2)
		two.Test.Name = "Второе издание"
		second := f.publish(t, two, 2)
		b := f.assign(t, second, f.now)
		three := variantSnapshotV3(t, true)
		three.Test.Name = "Третье издание"
		three.Test.Data.Instructions = "  <текст>\nвторая строка  "
		three.Test.Data.Attempts = &testAttempts{Limit: 4, ResultPolicy: "last", ReselectQuestions: true,
			IntervalSeconds: 180, AllowAfterPass: true}
		points := testNumber("17.0001")
		three.Test.Data.PassingMode, three.Test.PassingPercent, three.Test.PassingPoints = "points", nil, &points
		third := f.publish(t, three, 3)
		c := f.assign(t, third, f.now)
		limit := 45
		from, due := f.now.Add(-time.Minute), f.now.Add(time.Hour)
		c.setWindow(t, ctx, pool, from, due, &limit)
		// Четвёртая публикация и её назначение другому сотруднику не меняют первые три.
		four := singleQuestionAssignment(t)
		four.Test.Name, four.Test.Data.Instructions = "Другое название", "Чужая инструкция"
		fourth := f.publish(t, four, 4)
		foreign := f
		foreign.client, foreign.owner = other, otherID
		d := foreign.assign(t, fourth, f.now.Add(time.Minute))
		before := publishedHistory(t, ctx, pool, third)
		rows := f.page(t, "?collaborator_id="+otherID+"&status=cancelled", 3, 3)
		if rows[2].ID != a.id || rows[0].ID != max(b.id, c.id) || rows[1].ID != min(b.id, c.id) ||
			!rows[0].AssignedAt.Equal(rows[1].AssignedAt) || foreign.page(t, "", 1, 1)[0].ID != d.id {
			t.Fatal("нарушен порядок или смешаны получатели")
		}
		wantOld := portalPlayerInstruction{
			Description: "Описание", Instructions: one.Test.Data.Instructions, SectionsCount: 2, QuestionsCount: 5,
			TimeLimitSeconds: one.Test.TimeLimitSeconds, DeadlinePolicy: "soft", RequireAllSections: true,
			Attempts:    testAttempts{Limit: 1, ResultPolicy: "best", ReselectQuestions: true},
			PassingMode: "percent", PassingPercent: one.Test.PassingPercent,
		}
		wantSecond := wantOld
		wantSecond.QuestionsCount = 6
		wantThird := portalPlayerInstruction{
			Description: "Описание", Instructions: three.Test.Data.Instructions, SectionsCount: 2, QuestionsCount: 5,
			TimeLimitSeconds: &limit, CompletionPeriodDays: three.Test.CompletionPeriodDays,
			DeadlinePolicy: "soft", RequireAllSections: true, Attempts: *three.Test.Data.Attempts,
			PassingMode: "points", PassingPoints: &points,
		}
		want := map[string]struct {
			version     int
			name        string
			revision    int64
			instruction portalPlayerInstruction
		}{
			a.id: {1, one.Test.Name, a.revision, wantOld},
			b.id: {2, two.Test.Name, b.revision, wantSecond},
			c.id: {3, three.Test.Name, c.revision, wantThird},
		}
		for i, row := range rows {
			part := f.page(t, "?limit=1&offset="+strconv.Itoa(i), 3, 1)
			if part[0].ID != row.ID || row.Status != "assigned" || row.Availability != "available" ||
				!row.CanStart || row.CanContinue || row.CanStartNextAttempt || row.CanFinalize || row.AttemptsStarted != 0 ||
				row.AttemptsRemaining != row.AttemptsLimit || row.EffectiveDueAt != nil {
				t.Fatalf("неверная страница или доступность: %+v", row)
			}
			got := f.detail(t, row)
			expected := want[row.ID]
			if got.Revision != expected.revision || got.Version != expected.version || got.TestName != expected.name ||
				row.AttemptsLimit != expected.instruction.Attempts.Limit || !reflect.DeepEqual(got.Instruction, &expected.instruction) {
				t.Fatalf("версия %d: получено %+v, ожидалось %+v", got.Version, got.Instruction, expected)
			}
			if row.ID == c.id && (!sameAttemptTime(got.AvailableFrom, &from) || !sameAttemptTime(got.DueAt, &due)) {
				t.Fatal("потеряны индивидуальные сроки")
			}
		}
		f.page(t, "?limit=100&offset=3", 3, 0)
		for _, id := range []string{d.id, answerID2} {
			w := f.client.request(ctx, "GET", portalPlayerPath+"/"+id+"?collaborator_id="+otherID, nil)
			checkQuestionHTTPError(t, w, 404, "test_assignment_not_found", "id")
			checkBuilderJSON(t, errAssignmentMissing, w.Body.String())
		}
		if before != publishedHistory(t, ctx, pool, third) {
			t.Fatal("GET изменил назначение до запуска")
		}
		f.exec(t, "DELETE FROM portal_sessions WHERE collaborator_id=$1", f.owner)
		for _, path := range []string{portalPlayerPath, portalPlayerPath + "/" + a.id} {
			if w := f.client.request(ctx, "GET", path, nil); w.Code != 401 {
				t.Fatalf("после отзыва сессии %s: HTTP %d", path, w.Code)
			}
		}
	})
}

func (f portalReadFixture) periods(t *testing.T) {
	s := singleQuestionAssignment(t)
	s.Test.Data.DeadlinePolicy = "require_full_time"
	s.Test.Data.PassingMode, s.Test.PassingPercent = "none", nil
	s.Sections[0].Data.PassingMode, s.Sections[0].PassingPercent = "none", nil
	v := f.publish(t, s, 1)
	a := f.assign(t, v, f.now.Add(-time.Hour))
	for _, tc := range []struct {
		from, due    time.Duration
		limit        int
		availability string
	}{
		{time.Hour, 2 * time.Hour, 120, "waiting_start"},
		{-time.Hour, 10 * time.Minute, 120, "available"},
		{-time.Hour, 10 * time.Minute, 1200, "window_closed"},
		{-time.Hour, -time.Minute, 120, "window_closed"},
	} {
		from, due := f.now.Add(tc.from), f.now.Add(tc.due)
		a.setWindow(t, f.ctx, f.pool, from, due, &tc.limit)
		got := f.detail(t, f.page(t, "", 1, 1)[0])
		if got.Availability != tc.availability || got.Status != "assigned" || got.Revision != a.revision ||
			got.CanStart != (tc.availability == "available") || got.CanContinue || got.CanStartNextAttempt || got.CanFinalize ||
			got.AttemptsRemaining != 3 || !sameAttemptTime(got.AvailableFrom, &from) || !sameAttemptTime(got.DueAt, &due) {
			t.Fatalf("ожидалось окно %s: %+v", tc.availability, got)
		}
		in := got.Instruction
		if in == nil || in.TimeLimitSeconds == nil || *in.TimeLimitSeconds != tc.limit || in.DeadlinePolicy != "require_full_time" ||
			in.PassingMode != "none" || in.PassingPercent != nil || in.PassingPoints != nil || in.RequireAllSections {
			t.Fatalf("неверная инструкция диагностики: %+v", in)
		}
		a.checkUnstarted(t, f.ctx, f.pool)
	}
	f.exec(t, "UPDATE test_assignments SET status='expired',finished_at=due_at,finish_reason='deadline' WHERE id=$1", a.id)
	b := f.assign(t, v, f.now)
	f.exec(t, "UPDATE test_assignments SET status='cancelled',finished_at=now(),finish_reason='cancelled' WHERE id=$1", b.id)
	before := publishedHistory(t, f.ctx, f.pool, v)
	for _, row := range f.page(t, "", 2, 2) {
		got := f.detail(t, row)
		if got.Instruction != nil || got.CanStart || got.CanContinue || got.CanStartNextAttempt || got.CanFinalize ||
			got.AttemptsRemaining != 0 || got.ID == a.id && (got.Status != "expired" || got.Availability != "window_closed") ||
			got.ID == b.id && (got.Status != "cancelled" || got.Availability != "cancelled") {
			t.Fatalf("лишние сведения или действия закрытого назначения: %+v", got)
		}
	}
	if before != publishedHistory(t, f.ctx, f.pool, v) {
		t.Fatal("изменилось закрытое назначение")
	}
}

func testPortalReadProgress(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	for _, tc := range []struct {
		name, availability string
		answer             string
		interval           int
	}{
		{"Active", "in_progress", "", 0},
		{"NextSection", "in_progress", "", 0},
		{"TimedOut", "window_closed", "", 0},
		{"Waiting", "waiting_next_attempt", wrongChoice, 600},
		{"Ready", "next_attempt_available", wrongChoice, 60},
		{"RepeatClosed", "window_closed", wrongChoice, 60},
		{"Passed", "completed", rightChoice, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPortalReader(t, ctx, pool)
			s := singleQuestionAssignment(t)
			s.Sections[0].TimeLimitSeconds = nil
			s.Test.Data.Attempts.IntervalSeconds = tc.interval
			if tc.name == "NextSection" {
				// Первый раздел уже истёк. GET не должен открывать следующий.
				s = storedSnapshot(t, 2)
			}
			v := f.publish(t, s, 1)
			start, due, limit := f.now.Add(-5*time.Minute), f.now.Add(time.Hour), 1200
			if tc.name == "TimedOut" {
				limit = 120
			}
			if tc.name == "RepeatClosed" {
				due = start.Add(2 * time.Minute)
			}
			a := f.assign(t, v, start)
			a.setWindow(t, ctx, pool, start, due, &limit)
			first, err := fixtureStore(pool, start.Sub(attemptStartTime)).start(ctx, a.owner, a.id, answerID1, a.revision)
			if err != nil {
				t.Fatal(err)
			}
			a.attemptID = first.attemptID
			p := answerSession{ctx, pool, a, first}
			finished := start.Add(time.Second)
			if tc.answer != "" {
				p.out = p.finish(t, finished.Sub(attemptStartTime), p.request(finishStep(tc.answer)))
			}
			before := publishedHistory(t, ctx, pool, v)
			got := f.detail(t, f.page(t, "", 1, 1)[0])
			if before != publishedHistory(t, ctx, pool, v) {
				t.Fatal("GET изменил попытку, выдачу, ответы или результат")
			}
			waiting, next := tc.availability == "waiting_next_attempt", tc.availability == "next_attempt_available"
			if got.Status != p.out.status || got.Revision != p.out.revision || got.Availability != tc.availability ||
				got.CanStart || got.CanContinue != (tc.availability == "in_progress") || got.CanStartNextAttempt != next ||
				got.CanFinalize != (waiting || next) || (got.Instruction == nil) != (got.Status == "completed") ||
				got.AttemptsStarted != 1 || got.AttemptsLimit != p.out.assignment.AttemptLimit ||
				got.AttemptsRemaining != p.out.assignment.AttemptsRemaining || !sameAttemptTime(got.EffectiveDueAt, &due) {
				t.Fatalf("неверные показатели прохождения: %+v", got)
			}
			if waiting != (got.NextAttemptAt != nil) || waiting && !got.NextAttemptAt.Equal(finished.Add(10*time.Minute)) {
				t.Fatalf("неверный срок ожидания: %v", got.NextAttemptAt)
			}
		})
	}
}

func (f portalReadFixture) readFailure(t *testing.T) {
	v := f.publish(t, singleQuestionAssignment(t), 1)
	a := f.assign(t, v, f.now)
	history := publishedHistory(t, f.ctx, f.pool, v)

	// Авторизация работает через основной пул. В отдельном пуле прерываем
	// чтение страницы или второй запрос карточки за снимком публикации.
	cfg := f.pool.Config()
	var failAt int
	cfg.PrepareConn = func(context.Context, *pgx.Conn) (bool, error) {
		failAt--
		if failAt == 0 {
			return true, errors.New("ошибка соединения с PostgreSQL при чтении test_versions")
		}
		return true, nil
	}
	reader, err := pgxpool.NewWithConfig(f.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	f.client.handler = portalPlayerHandler(portalStore{f.pool}, reader)
	for _, tc := range []struct {
		suffix string
		query  int
	}{{"", 1}, {"/" + a.id, 1}, {"/" + a.id, 2}} {
		failAt = tc.query
		w := f.client.request(f.ctx, "GET", portalPlayerPath+tc.suffix, nil)
		checkQuestionResponse(t, w, 500, `{"error":"Internal Server Error"}`)
	}
	got := f.detail(t, f.page(t, "", 1, 1)[0])
	if got.Instruction == nil || !got.CanStart || history != publishedHistory(t, f.ctx, f.pool, v) {
		t.Fatal("после ошибки чтения потеряна инструкция или изменено назначение")
	}
}

func (f portalReadFixture) damaged(t *testing.T) {
	s := singleQuestionAssignment(t)
	v := f.publish(t, s, 1)
	good := f.assign(t, v, f.now)
	badRevision := f.insert(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,2,source_revision+1,published_by,published_by_login,data FROM test_versions WHERE id=$1`, v.ID)
	f.assign(t, testPublication{ID: badRevision}, f.now)
	s.GradingEngineVersion++
	f.assign(t, f.publish(t, s, 3), f.now)
	s = singleQuestionAssignment(t)
	s.Sections[0].Items[0].Question.Content = nil
	f.assign(t, f.publish(t, s, 4), f.now)
	s = singleQuestionAssignment(t)
	s.Test.Data.Attempts.Limit = 0
	f.assign(t, f.publish(t, s, 5), f.now)
	noLimit := f.insert(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,6,source_revision,published_by,published_by_login,data #- '{test,data,attempts,limit}'
		FROM test_versions WHERE id=$1`, v.ID)
	f.assign(t, testPublication{ID: noLimit}, f.now)
	s = singleQuestionAssignment(t)
	s.Test.Name = " "
	f.assign(t, f.publish(t, s, 7), f.now)
	before := publishedHistory(t, f.ctx, f.pool, v)
	for _, row := range f.page(t, "", 7, 7) {
		if row.ID == good.id {
			if !row.CanStart || f.detail(t, row).Instruction == nil {
				t.Fatal("некорректная публикация помешала чтению соседней")
			}
			continue
		}
		if row.Version != 4 && (row.CanStart || row.Availability != "window_closed" ||
			row.AttemptsLimit < 1 || row.AttemptsRemaining != 0 || row.NextAttemptAt != nil) {
			t.Fatalf("некорректная строка недоступной публикации: %+v", row)
		}
		w := f.client.request(f.ctx, "GET", portalPlayerPath+"/"+row.ID, nil)
		checkQuestionHTTPError(t, w, 500, "test_attempt_invalid_data", "attempt")
		checkBuilderJSON(t, errAttemptData, w.Body.String())
	}
	if before != publishedHistory(t, f.ctx, f.pool, v) {
		t.Fatal("ошибка чтения изменила данные назначения")
	}
}
