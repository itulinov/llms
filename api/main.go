package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) > 1 {
		if err := runCLI(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	// pgxpool читает PGHOST, PGPORT, PGUSER,
	// PGPASSWORD, PGDATABASE, PGSSLMODE.
	config, err := loadAuthConfig()
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, "")
	if err != nil {
		log.Fatal("Failed to configure PostgreSQL connection")
	}
	defer pool.Close()

	mux := http.NewServeMux()
	dummy, err := hashPassword("dummy-password-for-auth")
	if err != nil {
		log.Fatal(err)
	}
	auth := &authService{store: pgAuthStore{pool}, config: config, limiter: newLimiter(), dummy: dummy}
	auth.register(mux)
	portal := &authService{portal: true, store: portalStore{pool}, config: config, limiter: newLimiter(), dummy: dummy}
	portal.register(mux)
	registerEmployees(mux, auth, pool)
	registerStructure(mux, auth, pool)
	registerQuestions(mux, auth, pgQuestionStore{pool})
	tests := pgTestStore{pool}
	registerTests(mux, auth, tests)
	registerTestPublish(mux, auth, tests)
	registerTestVersions(mux, auth, tests)
	assignments := newAssignmentStore(pool)
	registerTestAssignments(mux, auth, assignments)
	registerTestResults(mux, auth, assignments)
	registerTestAnalytics(mux, auth, assignments)
	registerSelfAssignments(mux, portal, assignments)
	registerPortalPlayerRead(mux, portal, assignments)
	registerPortalPlayer(mux, portal, pgAttemptStore{pool: pool})
	registerPortalResults(mux, portal, assignments)
	previews := newPreviewSessions(time.Now)
	registerTestPreview(mux, auth, tests, previews)

	// Проверка API и PostgreSQL
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		checkCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		w.Header().Set("Content-Type", "application/json; charset=utf-8")

		if err := pool.Ping(checkCtx); err != nil {
			log.Println("Database health check failed")

			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":   "error",
				"database": "unavailable",
			})
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "ok",
			"database": "connected",
		})
	})

	// Информация о backend
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")

		_ = json.NewEncoder(w).Encode(map[string]string{
			"service":  "corporate-lms-api",
			"language": "go",
		})
	})

	requests, cancelRequests := context.WithCancel(ctx)
	defer cancelRequests()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{
		Addr: ":8080", Handler: auth.csrf(mux),
		BaseContext: func(net.Listener) context.Context { return requests },
	}
	log.Println("Go API listening on :8080")
	go func() {
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	timeoutsDone := make(chan struct{})
	go func() {
		defer close(timeoutsDone)
		worker := attemptTimeoutWorker{store: pgAttemptStore{pool: pool}}
		worker.run(ctx, time.Second)
	}()
	previews.run(ctx)
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	shutdownAPI(shutdown, server, cancelRequests, &activeExports)
	<-timeoutsDone
}

func shutdownAPI(shutdown context.Context, server *http.Server, cancelRequests context.CancelFunc, exports *exportRegistry) {
	exports.stopAccepting()
	if err := server.Shutdown(shutdown); err != nil {
		log.Print(err)
		// После срока штатного завершения прерываем в том числе ожидание
		// блокировок PostgreSQL, иначе pool.Close будет ждать обработчики.
		cancelRequests()
		if err := server.Close(); err != nil {
			log.Print(err)
		}
	}
	// Close закрывает соединения, но обработчик после выхода из транзакции
	// ещё может упаковывать XLSX. Ждём удаления временных файлов.
	exports.running.Wait()
}
