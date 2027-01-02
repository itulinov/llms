package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Изменяем исходную сессию перед повторным чтением. Для первой проверки
// и для второй используем обычный запрос pgAuthStore.
type analyticsRecheck struct {
	authStore
	calls  int
	change func()
}

// Клиент получил начало документа и закрыл соединение.
type interruptedExport struct{ http.ResponseWriter }

func (w interruptedExport) Write(data []byte) (int, error) {
	n, _ := w.ResponseWriter.Write(data[:len(data)/2])
	return n, io.ErrClosedPipe
}

func (s *analyticsRecheck) session(ctx context.Context, token []byte) (user, error) {
	s.calls++
	if s.calls == 2 {
		s.change()
	}
	return s.authStore.session(ctx, token)
}

func testAnalyticsExportSession(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	p, _ := completedResult(t, db)
	in := analyticsGrouped(analyticsEmployees, p.testID)
	in.Format, in.IncludePersonalData = "csv", true
	for _, tc := range []struct {
		name   string
		after  user
		status int
	}{
		{"ChangedOwner", user{ID: answerID2, Role: "admin"}, 401},
		{"ChangedRole", user{ID: answerID1, Role: "employee"}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{u: user{ID: answerID1, Role: "admin"}}
			switcher := &analyticsRecheck{authStore: store, change: func() { store.u = tc.after }}
			c.handler = analyticsHandler(pool, switcher)
			w := c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
			checkPlayError(t, w, tc.status, map[string]string{"error": http.StatusText(tc.status)})
		})
	}
	for _, tc := range []struct{ name, change, restore string }{
		{"Inactive", "UPDATE accounts SET is_active=false WHERE login=$1", "UPDATE accounts SET is_active=true WHERE login=$1"},
		{"Expired", "UPDATE auth_sessions SET created_at=now()-interval '2 days',expires_at=now()-interval '1 day' WHERE account_id=(SELECT id FROM accounts WHERE login=$1)", "UPDATE auth_sessions SET expires_at=now()+interval '1 hour' WHERE account_id=(SELECT id FROM accounts WHERE login=$1)"},
		{"Revoked", "DELETE FROM auth_sessions WHERE account_id=(SELECT id FROM accounts WHERE login=$1)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &analyticsRecheck{authStore: pgAuthStore{pool}, change: func() {
				if pool.Stat().AcquiredConns() != 0 {
					t.Error("снимок аналитики не закрыт перед проверкой сессии")
				}
				p.exec(t, tc.change, c.login)
			}}
			c.handler = analyticsHandler(pool, s)
			w := c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
			checkPlayError(t, w, 401, map[string]string{"error": "Unauthorized"})
			if s.calls != 2 || w.Header().Get("Content-Disposition") != "" {
				t.Fatal("файл передан без повторной проверки")
			}
			if tc.restore != "" {
				p.exec(t, tc.restore, c.login)
			}
		})
	}
}

func testAnalyticsExportLimits(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	p, _ := completedResult(t, db)
	auth := &authService{store: pgAuthStore{pool}}
	defaults := newAnalyticsExporter(newAnalyticsReader(newAssignmentStore(pool)), auth)
	in := analyticsGrouped(analyticsAttempts, p.testID)
	in.Format = "csv"
	run := func(ctx context.Context, h analyticsExporter, in analyticsRequest) *httptest.ResponseRecorder {
		c.handler = auth.RequireAuth(RequireRole("admin", h))
		return c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
	}
	for _, tc := range []struct {
		name   string
		change func(*analyticsExporter, *analyticsRequest)
		status int
		code   string
	}{
		{"Rows", func(h *analyticsExporter, in *analyticsRequest) { h.maxRows = 1 }, 422, analyticsExportLimit},
		{"Details", func(h *analyticsExporter, in *analyticsRequest) {
			h.maxRows = 1
			in.Metric, in.DetailPart, in.IncludePersonalData = "launches", "records", true
		}, 422, analyticsExportLimit},
		{"Size", func(h *analyticsExporter, in *analyticsRequest) { h.maxBytes = 100 }, 422, analyticsExportLimit},
		{"Flush", func(h *analyticsExporter, in *analyticsRequest) { h.maxBytes = 512; in.Report = analyticsEvents }, 422, analyticsExportLimit},
		{"Timeout", func(h *analyticsExporter, in *analyticsRequest) { h.timeout = 0 }, 503, analyticsTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, request := defaults, in
			tc.change(&h, &request)
			w := run(ctx, h, request)
			checkQuestionHTTPError(t, w, tc.status, tc.code, "")
			if w.Header().Get("Content-Disposition") != "" || strings.Contains(w.Body.String(), p.id) || len(h.reader.slots) != 0 || pool.Stat().AcquiredConns() != 0 {
				t.Fatal("передан фрагмент файла или не освобождены ресурсы")
			}
		})
	}
	t.Run("InvalidData", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		f.assign(t, v, f.now)
		f.exec(t, "UPDATE collaborators SET lastname='' WHERE id=$1", f.owner)
		request := analyticsGrouped(analyticsEmployees, f.testID)
		request.Format, request.IncludePersonalData = "csv", true
		w := run(ctx, defaults, request)
		checkQuestionHTTPError(t, w, 500, analyticsInvalidData, "")
		if w.Header().Get("Content-Disposition") != "" {
			t.Fatal("передан неполный отчёт")
		}
		const label = "\u200b\t=Номер;\"1\"\nКириллица"
		f.exec(t, "UPDATE collaborators SET lastname=$1 WHERE id=$2", label, f.owner)
		var logs bytes.Buffer
		defer log.SetOutput(log.Writer())
		log.SetOutput(&logs)
		report := readAnalyticsCSV(t, run(ctx, defaults, request))
		if report.data[0]["label"] != "'"+label {
			t.Fatal("не защищено ФИО", report.data)
		}
		for _, secret := range []string{f.owner, f.testID, c.cookie.Value, c.login, "Кириллица", "SELECT"} {
			if strings.Contains(logs.String(), secret) {
				t.Fatal("журнал содержит данные выгрузки")
			}
		}
		for _, key := range []string{"admin=", "report=employees", "format=csv", "personal=true", "rows=1", "bytes=", "duration_ms=", "result=ok"} {
			if !strings.Contains(logs.String(), key) {
				t.Fatalf("нет поля %s в журнале", key)
			}
		}
	})
	t.Run("InterruptedTransfer", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("TMPDIR", dir)
		request := in
		request.Format = "xlsx"
		before := analyticsHistory(t, ctx, pool)
		var logs bytes.Buffer
		defer log.SetOutput(log.Writer())
		log.SetOutput(&logs)
		handler := auth.RequireAuth(RequireRole("admin", defaults))
		c.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler.ServeHTTP(interruptedExport{w}, r)
		})
		w := c.request(ctx, "POST", analyticsExportPath, builderJSON(t, request))
		if w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) ||
			!strings.Contains(logs.String(), "result=transfer_failed") || strings.Contains(logs.String(), "result=ok") {
			t.Fatal("обрыв при передаче XLSX не зарегистрирован")
		}
		checkExcelCleanup(t, dir)
		if len(defaults.reader.slots) != 0 || pool.Stat().AcquiredConns() != 0 {
			t.Fatal("после обрыва остались занятые соединения или места чтения")
		}
		// Повтор от той же сессии должен сразу занять место выгрузки.
		if out := readAnalyticsCSV(t, run(ctx, defaults, in)); len(out.data) != 2 {
			t.Fatal("повтор после обрыва вернул неполный отчёт")
		}
		if before != analyticsHistory(t, ctx, pool) {
			t.Fatal("обрыв или повтор выгрузки изменил исходные данные")
		}
	})
	t.Run("CancelAndBusy", func(t *testing.T) {
		// Две сессии занимают места на разных обработчиках одного процесса.
		// Оба запроса приостановлены в настоящих транзакциях перед FETCH.
		pause := &analyticsPause{"FETCH FORWARD", make(chan uint32), make(chan struct{})}
		cfg := pool.Config()
		cfg.ConnConfig.Tracer = pause
		reader, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		wait, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		defer close(pause.resume)
		body := builderJSON(t, in)
		launch := func(a questionAdmin) (<-chan *httptest.ResponseRecorder, context.CancelFunc) {
			a.handler = analyticsHandler(reader, pgAuthStore{pool})
			child, cancel := context.WithCancel(wait)
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- a.request(child, "POST", analyticsExportPath, body) }()
			select {
			case <-pause.pid:
			case w := <-done:
				cancel()
				t.Fatalf("запрос завершился до FETCH: HTTP %d", w.Code)
			case <-wait.Done():
				cancel()
				t.Fatal(wait.Err())
			}
			return done, cancel
		}
		first, cancelFirst := launch(c.questionAdmin)
		defer cancelFirst()
		checkQuestionHTTPError(t, run(wait, defaults, in), 429, analyticsExportBusy, "")
		second, cancelSecond := launch(db.admin)
		defer cancelSecond()
		third := analyticsHandler(pool, &fakeStore{u: user{ID: answerID1, Role: "admin"}})
		checkQuestionHTTPError(t, questionRequest(third, "POST", analyticsExportPath, string(body)), 429, analyticsExportBusy, "")
		cancelFirst()
		cancelSecond()
		for _, done := range []<-chan *httptest.ResponseRecorder{first, second} {
			select {
			case w := <-done:
				checkQuestionHTTPError(t, w, 503, analyticsTimeout, "")
			case <-wait.Done():
				t.Fatal("экспорт не обработал отмену запроса")
			}
		}
		waitForAnalyticsRelease(t, wait, reader)
		h := defaults
		h.maxRows = 2
		if out := readAnalyticsCSV(t, run(ctx, h, in)); len(out.data) != 2 {
			t.Fatal("повтор на границе лимита", out.data)
		}
	})
}
