package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func registerTestAnalytics(mux *http.ServeMux, auth *authService, store pgAssignmentStore) {
	reader := newAnalyticsReader(store)
	export := newAnalyticsExporter(reader, auth)
	mux.Handle("POST "+analyticsExportPath, auth.RequireAuth(RequireRole("admin", export)))
	mux.Handle("POST "+analyticsDetailsPath, auth.RequireAuth(RequireRole("admin", http.HandlerFunc(reader.details))))
	mux.Handle("POST "+analyticsSummaryPath, auth.RequireAuth(RequireRole("admin", http.HandlerFunc(reader.report))))
	mux.Handle("POST "+analyticsOptionsPath, auth.RequireAuth(RequireRole("admin", http.HandlerFunc(reader.options))))
	mux.Handle("POST "+analyticsReportPath, auth.RequireAuth(RequireRole("admin", http.HandlerFunc(reader.report))))
}

type analyticsReader struct {
	store pgAssignmentStore
	slots chan struct{}
}

func newAnalyticsReader(store pgAssignmentStore) analyticsReader {
	// Оставляем минимум половину обычного пула для прохождений и команд Admin.
	n := max(1, min(4, int(store.pool.Stat().MaxConns())/2))
	return analyticsReader{store, make(chan struct{}, n)}
}

type analyticsSnapshot struct {
	export *analyticsExport
	tx     pgx.Tx
	at     time.Time
}

// В срок запроса входит ожидание свободного места и соединения. Локальный
// лимит отдельной команды PostgreSQL снимается при завершении транзакции.
func (r analyticsReader) read(parent context.Context, run func(context.Context, analyticsSnapshot) error) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	return r.snapshot(ctx, 10*time.Second, run)
}

func (r analyticsReader) snapshot(ctx context.Context, statementTimeout time.Duration, run func(context.Context, analyticsSnapshot) error) error {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.store.pool, opts, func(tx pgx.Tx) error {
		var at time.Time
		// У разных периодов и наборов UUID сильно различается число строк.
		// Общий план после прогрева занижает его для кадровых группировок.
		// На 10 000 сотрудников JIT компилирует сотни выражений дольше
		// самого отчёта. Все настройки действуют только до конца транзакции.
		if err := tx.QueryRow(ctx, `SELECT transaction_timestamp(),
			set_config('statement_timeout', $1, true),
			set_config('plan_cache_mode', 'force_custom_plan', true),
			set_config('jit', 'off', true)`,
			strconv.FormatInt(statementTimeout.Milliseconds(), 10)).Scan(&at, nil, nil, nil); err != nil {
			return err
		}
		return run(ctx, analyticsSnapshot{tx: tx, at: at.UTC()})
	})
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (r analyticsReader) report(w http.ResponseWriter, req *http.Request) {
	in, problem := readAnalyticsRequest(req)
	if problem != nil {
		writeAnalyticsError(w, problem)
		return
	}
	var out analyticsResponse[analyticsGroup]
	err := r.read(req.Context(), func(ctx context.Context, s analyticsSnapshot) error {
		return s.buildReport(ctx, in, &out)
	})
	if err != nil {
		writeAnalyticsError(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func (s analyticsSnapshot) buildReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	if err := s.validateLinks(ctx, in.Filters); err != nil {
		return err
	}
	*out = analyticsResponse[analyticsGroup]{
		ServerTime: s.at, Report: in.Report, Filters: in.Filters, Period: in.Period,
		Timezone: in.Timezone, GroupBy: in.GroupBy, AttemptScope: in.AttemptScope,
		Items: []analyticsGroup{}, Warnings: []string{}, Excluded: []analyticsExclusion{},
	}
	switch in.Report {
	case analyticsSummary, analyticsDynamics:
		return s.periodReport(ctx, in, out)
	case analyticsAssignments:
		return s.assignmentReport(ctx, in, out)
	case analyticsResults:
		return s.resultReport(ctx, in, out)
	case analyticsAttempts:
		return s.attemptReport(ctx, in, out)
	case analyticsSections:
		return s.sectionReport(ctx, in, out)
	case analyticsQuestions:
		return s.questionReport(ctx, in, out)
	case analyticsDistribution:
		return s.distributionReport(ctx, in, out)
	case analyticsEvents:
		return s.eventReport(ctx, in, out)
	case analyticsTests, analyticsPublications, analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions:
		return s.groupReport(ctx, in, out)
	default:
		return unsupportedAnalytics("report")
	}
}

func analyticsInteger(n int64) *testNumber {
	value := testNumber(strconv.FormatInt(n, 10))
	return &value
}

func writeAnalyticsError(w http.ResponseWriter, err error) string {
	status, problem := analyticsFailure(err)
	if problem == nil {
		fail(w, status)
		return "service_unavailable"
	}
	reply(w, status, problem)
	return problem.Code
}

func analyticsFailure(err error) (int, *analyticsError) {
	var problem *analyticsError
	var dbErr *pgconn.PgError
	var connectErr *pgconn.ConnectError
	errors.As(err, &dbErr)
	switch {
	case errors.Is(err, errAnalyticsSelection):
		return http.StatusNotFound, &analyticsError{"test_analytics_not_found", "selection", "Группа или связь недоступна в выбранном отчёте"}
	case errors.As(err, &problem):
		switch problem.Code {
		case analyticsValidationFailed:
			return http.StatusBadRequest, problem
		case analyticsExportLimit:
			return http.StatusUnprocessableEntity, problem
		case analyticsExportBusy:
			return http.StatusTooManyRequests, problem
		}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled), pgconn.Timeout(err),
		dbErr != nil && dbErr.Code == "57014":
		return http.StatusServiceUnavailable, &analyticsError{analyticsTimeout, "", "Превышено время ожидания отчёта"}
	case errors.As(err, &connectErr), pgconn.SafeToRetry(err),
		dbErr != nil && (strings.HasPrefix(dbErr.Code, "08") || dbErr.Code == "57P01" || dbErr.Code == "53300"):
		return http.StatusServiceUnavailable, nil
	}
	return http.StatusInternalServerError, &analyticsError{analyticsInvalidData, "", "Не удалось сформировать отчёт"}
}
