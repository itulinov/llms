package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const migration013 = "013_create_test_attempts"
const invalidActive013 = "013: невозможно однозначно восстановить назначения "

// Ветка scripts/migrate.sh для начатых прохождений. До COMMIT проверяем
// именно перенесённые строки. Не выдаём вопросы и не запускаем таймеры.
func migrateAttempts(ctx context.Context, pool *pgxpool.Pool, sql string) (bool, error) {
	var applied bool
	var bad []string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(20260101)"); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO public.schema_migrations(version) VALUES ($1)
			ON CONFLICT (version) DO NOTHING`, migration013)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		applied = true
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT assignment_id::text FROM pg_temp.active_013 ORDER BY assignment_id")
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		store := pgAttemptStore{pool: pool}
		for _, id := range ids {
			var a lockedAssignment
			if err := a.scan(tx.QueryRow(ctx, selectAssignment+"WHERE id=$1 FOR UPDATE", id)); err != nil {
				return err
			}
			err := a.load(ctx, tx)
			if err == nil {
				// Как при state, сверяем активность и истёкшие таймеры с часами БД.
				// Сроки, наступившие за время переноса, обработает уже запущенный API.
				err = store.readTime(ctx, tx, &a)
			}
			if err != nil {
				var problem *testError
				if !errors.As(err, &problem) {
					return err
				}
				bad = append(bad, id)
			} else if a.active == nil || a.updateDeadlines() != nil {
				bad = append(bad, id)
			}
		}
		if len(bad) != 0 {
			return errAttemptData
		}
		_, err = tx.Exec(ctx, "INSERT INTO pg_temp.verified_013 SELECT unnest($1::text[])::uuid", ids)
		return err
	})
	if err == nil {
		return applied, nil
	}
	// В ошибках драйвера и PostgreSQL могут быть ответы сотрудника.
	if len(bad) != 0 {
		return false, errors.New(invalidActive013 + strings.Join(bad, ", "))
	}
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23514" && strings.HasPrefix(dbErr.Message, invalidActive013) {
		return false, errors.New(dbErr.Message)
	}
	return false, fmt.Errorf("не удалось применить миграцию 013 (%s)", timeoutErrorCode(err))
}
