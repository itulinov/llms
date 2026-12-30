package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

// Отдельный лимит для каждого частичного индекса. Массовое истечение
// незапущенных назначений не должно вытеснять таймеры активных попыток.
const (
	timeoutBatchSize = 16
	assignedTimeout  = selectAssignment + `WHERE status='assigned'
		AND due_at <= coalesce($1::timestamptz, statement_timestamp())
		AND id::text <> ALL($2::text[])
		ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED`
	activeTimeout = selectAssignment + `WHERE status='in_progress'
		AND next_timeout_at <= coalesce($1::timestamptz, statement_timestamp())
		AND id::text <> ALL($2::text[])
		ORDER BY next_timeout_at LIMIT 1 FOR UPDATE SKIP LOCKED`
)

type attemptTimeoutWorker struct {
	store pgAttemptStore
	// Задержка повторной обработки повреждённых записей локальна для
	// обработчика. Она не меняет сроки в БД и не мешает запросам сотрудника.
	retryAfter map[string]time.Time
}

func (w *attemptTimeoutWorker) run(ctx context.Context, interval time.Duration) {
	timer := time.NewTimer(0) // Сразу проверяем сроки, пропущенные за время остановки API.
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			err := w.batch(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				log.Printf("Не удалось выбрать сроки назначений тестов (%s)", timeoutErrorCode(err))
				timer.Reset(5 * interval)
			} else {
				timer.Reset(interval)
			}
		}
	}
}

// Не записываем в журнал текст ошибок с данными публикации или ответа.
func timeoutErrorCode(err error) string {
	var problem *testError
	var dbErr interface{ SQLState() string }
	switch {
	case errors.As(err, &problem):
		return problem.Code
	case errors.As(err, &dbErr):
		return dbErr.SQLState()
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	default:
		return fmt.Sprintf("%T", err)
	}
}

func (w *attemptTimeoutWorker) batch(ctx context.Context) error {
	var cutoff *time.Time
	if w.store.now != nil {
		cutoff = attemptTimestamp(w.store.now())
	}
	now := time.Now()
	skip := make([]string, 0, len(w.retryAfter))
	for id, retry := range w.retryAfter {
		if now.Before(retry) {
			skip = append(skip, id)
		} else {
			delete(w.retryAfter, id)
		}
	}
	for _, query := range []string{activeTimeout, assignedTimeout} {
		for range timeoutBatchSize {
			id, err := w.store.processTimeout(ctx, query, cutoff, skip)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if id == "" {
				if err != nil {
					return err
				}
				break
			}
			if err != nil {
				log.Printf("Не удалось обработать срок назначения теста %s (%s)", id, timeoutErrorCode(err))
				if w.retryAfter == nil {
					w.retryAfter = make(map[string]time.Time)
				}
				w.retryAfter[id] = time.Now().Add(time.Minute)
				skip = append(skip, id)
			}
		}
	}
	return nil
}

// Захватываем только одно назначение. Время выборки служит фильтром,
// окончательное решение принимает общий движок после всех блокировок.
func (s pgAttemptStore) processTimeout(ctx context.Context, query string, cutoff *time.Time, skip []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var a lockedAssignment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := a.scan(tx.QueryRow(ctx, query, cutoff, skip))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if a.status == "in_progress" {
			if err := a.load(ctx, tx); err != nil {
				return err
			}
		}
		if err := s.readTime(ctx, tx, &a); err != nil {
			return err
		}
		if !a.advance() {
			// Несогласованный срок нельзя без конца выбирать в той же партии.
			return errAttemptData
		}
		// Без resume: фоновый переход не выдаёт первый вопрос нового раздела.
		return a.save(ctx, tx)
	})
	return a.id, err
}
