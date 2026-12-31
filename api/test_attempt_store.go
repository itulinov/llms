package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pgAttemptStore struct {
	pool    *pgxpool.Pool
	portal  bool             // Публичные команды требуют действующей сессии и только сводки результата.
	now     func() time.Time // Только для тестов. В рабочем режиме время даёт PostgreSQL.
	shuffle variantShuffle
}

func (s pgAttemptStore) readTime(ctx context.Context, tx pgx.Tx, a *lockedAssignment) error {
	var now time.Time
	if s.now != nil {
		now = s.now()
	} else if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return err
	}
	a.now = attemptInstant(now)
	if a.now.IsZero() || a.now.Year() < 1 || a.now.Year() > 9999 {
		return errAttemptData
	}
	if a.status == "in_progress" {
		// clock_timestamp() может сдвинуться назад. Фоновые переходы
		// не меняют last_activity_at, но их границы уже зафиксированы.
		if a.lastActivityAt != nil && a.now.Before(*a.lastActivityAt) || a.now.Before(a.series.finishedAt) {
			return errAttemptData
		}
		if r := a.before; r != nil {
			if a.now.Before(r.lastActivityAt) || a.now.Before(r.sectionStartedAt) {
				return errAttemptData
			}
			for _, q := range r.questions {
				if q.expired && a.now.Before(*q.deadline) {
					return errAttemptData
				}
			}
		}
	}
	return nil
}

type lockedAnswer struct {
	id       string
	revision int64
	scored   bool
}

// Все данные живут в пределах одной транзакции. Внешняя редакция одна,
// редакции дочерних строк нужны только для контроля записи.
type lockedAssignment struct {
	id, status, versionID, testID                string
	revision                                     int64
	startedAt                                    *time.Time
	availableFrom, dueAt, effectiveDueAt         *time.Time
	timeLimitSeconds                             *int
	lastActivityAt, nextTimeoutAt, nextAttemptAt *time.Time
	attemptsStarted                              int
	creditedAttemptID                            string
	creditedFinishedAt                           time.Time
	invalidated                                  bool
	series                                       attemptSeries
	legacySummaryOnly                            bool
	snapshot                                     *testSnapshot
	now                                          time.Time

	attemptID       string
	attemptRevision int64
	active          *testAttempt
	before          *attemptRecord
	answers         []lockedAnswer
}

func (s pgAttemptStore) transact(ctx context.Context, owner string, cmd assignmentCommand) (*assignmentReceipt, error) {
	if !questionUUID.MatchString(owner) {
		return nil, errAssignmentNotFound
	}
	hash, err := cmd.fingerprint()
	if err != nil {
		return nil, err
	}
	var receipt assignmentReceipt
	var refusal error
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		a, err := lockAssignment(ctx, tx, owner, cmd.assignmentID)
		if err != nil {
			return err
		}
		receipt, err = cmd.previous(ctx, tx, hash)
		if err == nil {
			err = a.load(ctx, tx)
		}
		// После ожидания назначения, попытки и ответов проверяем доступ
		// даже для state и повтора, в том числе при конфликте request_id.
		if s.portal {
			if sessionErr := lockPortalSession(ctx, tx, owner); sessionErr != nil {
				return sessionErr
			}
		}
		if err != nil {
			return err
		}
		if err := s.readTime(ctx, tx, a); err != nil {
			return err
		}
		// Таймеры действуют и при повторе ранее принятой команды.
		changed := a.advance()
		if receipt.replayed || cmd.action == readAttempt {
			// Даже при потере подтверждения возвращаем текущий вопрос,
			// в том числе после смены раздела за время отсутствия.
			changed = a.resume() || changed
		} else if refusal = a.check(cmd, changed); refusal == nil {
			switch cmd.action {
			case startAttempt, nextAttempt:
				err = s.prepareStart(ctx, tx, a)
				if errors.Is(err, errAssignmentRevision) {
					// Окно запуска закрылось во время формирования варианта.
					refusal, err = errAssignmentRevision, nil
				}
			case finalizeAssignment:
				a.lastActivityAt = &a.now
			case submitAnswer, moveQuestion, finishAttempt:
				err = a.submit(cmd.attemptCommand)
			default:
				return invalidTestField("action", "Команда назначения недоступна")
			}
			if err != nil {
				return err
			}
			changed = true
		}
		// Отказ из-за истёкшего времени не откатывает серверный переход.
		// При любой ошибке записи не возвращаем даже готовое подтверждение.
		if changed {
			if err := a.save(ctx, tx); err != nil {
				return err
			}
		}
		if !receipt.replayed && refusal == nil && cmd.action != readAttempt {
			if err := cmd.remember(ctx, tx, hash, a); err != nil {
				return err
			}
			receipt.acceptedRevision, receipt.acceptedAttemptID = a.revision, a.attemptID
		}
		a.fillReceipt(&receipt)
		return a.fillResults(ctx, tx, &receipt, !s.portal)
	})
	if err != nil {
		return nil, err
	}
	return &receipt, refusal
}

func (a *lockedAssignment) check(c assignmentCommand, advanced bool) error {
	if advanced || c.expectedRevision != a.revision {
		return errAssignmentRevision
	}
	if c.attemptID != "" && !strings.EqualFold(c.attemptID, a.attemptID) {
		return errAttemptClosed
	}
	if a.status != "assigned" && a.status != "in_progress" {
		return errAttemptClosed
	}
	if c.action == startAttempt && a.status != "assigned" {
		return errAttemptClosed
	}
	if (c.action == nextAttempt || c.action == finalizeAssignment) && (a.status != "in_progress" || a.active != nil) {
		return errNextAttemptUnavailable
	}
	if c.action == nextAttempt && a.series.phase(false, a.now) != assignmentReady {
		return errNextAttemptUnavailable
	}
	return nil
}

const selectAssignment = `SELECT id::text, status, test_version_id::text, test_id::text, revision,
		available_from, due_at, effective_due_at, time_limit_seconds, last_activity_at,
		next_attempt_at, attempts_started, coalesce(credited_attempt_id::text,''), started_at, invalidated_at IS NOT NULL
		FROM test_assignments `

func (a *lockedAssignment) scan(row pgx.Row) error {
	return row.Scan(&a.id, &a.status, &a.versionID, &a.testID, &a.revision,
		&a.availableFrom, &a.dueAt, &a.effectiveDueAt, &a.timeLimitSeconds, &a.lastActivityAt,
		&a.nextAttemptAt, &a.attemptsStarted, &a.creditedAttemptID, &a.startedAt, &a.invalidated)
}

func lockAssignment(ctx context.Context, tx pgx.Tx, owner, id string) (*lockedAssignment, error) {
	var a lockedAssignment
	err := a.scan(tx.QueryRow(ctx, selectAssignment+`WHERE id=$1 AND collaborator_id=$2 FOR UPDATE`, id, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errAssignmentNotFound
	}
	return &a, err
}

func (a *lockedAssignment) load(ctx context.Context, tx pgx.Tx) error {
	var p testPublication
	var raw json.RawMessage
	err := tx.QueryRow(ctx, `SELECT test_id::text, source_revision, data FROM test_versions
		WHERE id=$1 AND test_id=$2`, a.versionID, a.testID).Scan(&p.TestID, &p.SourceRevision, &raw)
	if err != nil {
		return err
	}
	snapshot, problem := p.readSnapshot(raw)
	if problem != nil {
		return problem
	}
	a.snapshot = snapshot
	if a.status == "completed" {
		return a.loadSeries(ctx, tx)
	}
	if a.status != "in_progress" {
		return nil
	}

	r, err := a.readAttempt(ctx, tx, false)
	if errors.Is(err, pgx.ErrNoRows) {
		return a.loadSeries(ctx, tx)
	}
	if err != nil {
		return err
	}
	if a.availableFrom != nil && r.startedAt.Before(*a.availableFrom) {
		return errAttemptData
	}
	a.active, err = r.restore(snapshot, a.timeLimitSeconds)
	if err != nil {
		return err
	}
	// Сравниваем два представления движка. У jsonb могут отличаться
	// пробелы, порядок ключей и формат десятичных чисел.
	a.before, err = a.active.record(r.lastActivityAt, r.data.Legacy)
	return err
}

func (a *lockedAssignment) readAttempt(ctx context.Context, tx pgx.Tx, review bool) (*attemptRecord, error) {
	// Между попытками активной строки нет. Закрытая история не участвует
	// в блокировках при изменении текущего ответа.
	var r attemptRecord
	var id string
	var revision int64
	var raw json.RawMessage
	var number int
	var sectionStarted, lastActivity *time.Time
	query := `SELECT id::text, revision, attempt_number, status, started_at, expires_at,
		last_activity_at, issued_count, coalesce(current_section_id::text,''), coalesce(current_position,0),
		section_started_at, section_deadline, data, finished_at, coalesce(finish_reason,'')`
	const from = " FROM test_assignment_attempts WHERE assignment_id=$1"
	fields := []any{&id, &revision, &number, &r.status, &r.startedAt, &r.expiresAt,
		&lastActivity, &r.issuedCount, &r.currentSectionID, &r.currentPosition, &sectionStarted, &r.sectionDeadline,
		&raw, &r.finishedAt, &r.finishReason}
	args := []any{a.id}
	if review {
		query += ", effective_due_at" + from + " AND status='completed' AND id=$2"
		fields = append(fields, &r.effectiveDueAt)
		args = append(args, a.creditedAttemptID)
	} else {
		// У активной попытки срок совпадает с заблокированным назначением.
		// Этим же запросом migrate-013 проверяет данные до добавления колонки.
		r.effectiveDueAt = a.effectiveDueAt
		query += from + " AND status='in_progress' ORDER BY attempt_number FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, args...).Scan(fields...)
	if err != nil {
		return nil, err
	}
	if sectionStarted == nil || lastActivity == nil || json.Unmarshal(raw, &r.data) != nil {
		return nil, errAttemptData
	}
	if !review {
		if number != a.attemptsStarted {
			return nil, errAttemptData
		}
		a.attemptID, a.attemptRevision = id, revision
	}
	r.sectionStartedAt, r.lastActivityAt = *sectionStarted, *lastActivity
	return &r, a.readAnswers(ctx, tx, id, &r)
}

const attemptQuestionColumns = `section_id::text, item_id::text, position, section_position,
		question_id::text, question_revision, (max_score*10000)::bigint, coalesce(max_answer_attempts,0), data,
		started_at, answered_at, question_deadline, attempts_used, answer_locked, time_expired,
		answer, is_correct, (score*10000)::bigint`

func (q *attemptQuestionRecord) scanFields() []any {
	return []any{&q.sectionID, &q.itemID, &q.position, &q.sectionPosition,
		&q.questionID, &q.questionRevision, &q.maxScore, &q.maxAttempts, &q.data,
		&q.startedAt, &q.answeredAt, &q.deadline, &q.attemptsUsed, &q.locked, &q.expired,
		&q.answer, &q.correct, &q.score}
}

func (a *lockedAssignment) readAnswers(ctx context.Context, tx pgx.Tx, id string, r *attemptRecord) error {
	query := `SELECT ` + attemptQuestionColumns + `, id::text, revision FROM test_assignment_answers
		WHERE assignment_id=$1 AND attempt_id=$2 ORDER BY position`
	if r.status == "in_progress" {
		query += " FOR UPDATE"
	}
	rows, err := tx.Query(ctx, query, a.id, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key lockedAnswer
		var q attemptQuestionRecord
		if err := rows.Scan(append(q.scanFields(), &key.id, &key.revision)...); err != nil {
			return err
		}
		// У пропуска в старых данных может быть SQL NULL, хотя движок
		// уже оценивает его в ноль. При завершении нужен ноль и в БД.
		key.scored = q.score != nil
		if r.status == "in_progress" {
			a.answers = append(a.answers, key)
		}
		r.questions = append(r.questions, q)
	}
	return rows.Err()
}

func (a *lockedAssignment) save(ctx context.Context, tx pgx.Tx) error {
	if a.status == "expired" {
		return tx.QueryRow(ctx, `UPDATE test_assignments SET status='expired', finished_at=due_at,
			finish_reason='deadline', next_timeout_at=NULL WHERE id=$1 AND revision=$2 AND status='assigned'
			RETURNING revision`, a.id, a.revision).Scan(&a.revision)
	}
	if a.active == nil {
		return a.finalize(ctx, tx)
	}
	if a.lastActivityAt == nil {
		return errAttemptData
	}
	if err := a.updateDeadlines(); err != nil {
		return err
	}
	after, err := a.active.record(*a.lastActivityAt, a.before != nil && a.before.data.Legacy)
	if err != nil {
		return err
	}
	if a.before == nil {
		return a.insertAttempt(ctx, tx, after)
	}
	var batch pgx.Batch
	if err := a.queueAnswers(&batch, after); err != nil {
		return err
	}
	if a.active.result != nil {
		return a.saveFinishedAttempt(ctx, tx, &batch, after)
	}
	batch.Queue(`UPDATE test_assignment_attempts SET last_activity_at=$3, current_section_id=$4,
		current_position=$5, section_started_at=$6, section_deadline=$7, data=$8
		WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision,
		after.lastActivityAt, after.currentSectionID, after.currentPosition, after.sectionStartedAt, after.sectionDeadline, after.data).
		Exec(checkAttemptWrite)
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `UPDATE test_assignments SET last_activity_at=$3, next_timeout_at=$4
		WHERE id=$1 AND revision=$2 RETURNING revision`,
		a.id, a.revision, a.lastActivityAt, a.nextTimeoutAt).Scan(&a.revision)
}

func checkAttemptWrite(tag pgconn.CommandTag) error {
	if tag.RowsAffected() != 1 {
		return errAttemptData
	}
	return nil
}
