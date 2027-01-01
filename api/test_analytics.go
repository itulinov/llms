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
	tx pgx.Tx
	at time.Time
}

// В срок запроса входит ожидание свободного места и соединения. Локальный
// лимит отдельной команды PostgreSQL снимается при завершении транзакции.
func (r analyticsReader) read(parent context.Context, run func(context.Context, analyticsSnapshot) error) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, r.store.pool, opts, func(tx pgx.Tx) error {
		var at time.Time
		if err := tx.QueryRow(ctx, `SELECT transaction_timestamp(),
			set_config('statement_timeout', '10s', true)`).Scan(&at, nil); err != nil {
			return err
		}
		return run(ctx, analyticsSnapshot{tx, at.UTC()})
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
		if err := s.validateLinks(ctx, in.Filters); err != nil {
			return err
		}
		out = analyticsResponse[analyticsGroup]{
			ServerTime: s.at, Report: in.Report, Filters: in.Filters, Period: in.Period,
			Timezone: in.Timezone, GroupBy: in.GroupBy, AttemptScope: in.AttemptScope,
			Items: []analyticsGroup{}, Warnings: []string{}, Excluded: []analyticsExclusion{},
		}
		if in.Report == analyticsAssignments {
			return s.assignmentReport(ctx, in, &out)
		}
		sql, args, err := analyticsReportSQL(in, s.at)
		if err != nil {
			return err
		}
		return s.countGroups(ctx, sql, args, &out)
	})
	if err != nil {
		writeAnalyticsError(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func analyticsInteger(n int64) *testNumber {
	value := testNumber(strconv.FormatInt(n, 10))
	return &value
}

// Из БД в обычную страницу попадают только ключи групп и числа. Даже при
// пустой странице итог относится ко всей отфильтрованной совокупности.
func (s analyticsSnapshot) countGroups(ctx context.Context, sql string, args pgx.NamedArgs, out *analyticsResponse[analyticsGroup]) error {
	var page []struct {
		Key *string `json:"key"`
		N   int64   `json:"n"`
	}
	var total int64
	if err := s.tx.QueryRow(ctx, sql, args).Scan(&out.Total, &total, &page); err != nil {
		return err
	}
	id, basis := analyticsCount(out.Report, out.Period.Basis)
	count := func(n int64) []analyticsMetric {
		return []analyticsMetric{{ID: id, Unit: "count", Value: analyticsInteger(n), SampleSize: n, Basis: basis, DetailParts: []string{"records"}}}
	}
	out.Totals = count(total)
	for _, row := range page {
		group := analyticsGroup{Metrics: count(row.N)}
		if row.Key == nil {
			group.Selection.Missing, group.Label = true, "Нет данных"
		} else {
			group.Selection.Value, group.Label = *row.Key, *row.Key
		}
		out.Items = append(out.Items, group)
	}
	return nil
}

func writeAnalyticsError(w http.ResponseWriter, err error) {
	var problem *analyticsError
	var dbErr *pgconn.PgError
	var connectErr *pgconn.ConnectError
	errors.As(err, &dbErr)
	switch {
	case errors.As(err, &problem) && problem.Code == analyticsValidationFailed:
		reply(w, http.StatusBadRequest, problem)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled), pgconn.Timeout(err),
		dbErr != nil && dbErr.Code == "57014":
		reply(w, http.StatusServiceUnavailable, analyticsError{analyticsTimeout, "", "Превышено время ожидания отчёта"})
	case errors.As(err, &connectErr), pgconn.SafeToRetry(err),
		dbErr != nil && (strings.HasPrefix(dbErr.Code, "08") || dbErr.Code == "57P01" || dbErr.Code == "53300"):
		fail(w, http.StatusServiceUnavailable)
	default:
		reply(w, http.StatusInternalServerError, analyticsError{analyticsInvalidData, "", "Не удалось сформировать отчёт"})
	}
}
