package main

import (
	"bytes"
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
	pool *pgxpool.Pool
	now  func() time.Time // Только для тестов. В рабочем режиме время даёт PostgreSQL.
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
	return nil
}

type lockedAnswer struct {
	id       string
	revision int64
}

// Все данные живут в пределах одной транзакции. Внешняя редакция одна,
// редакции дочерних строк нужны только для контроля записи.
type lockedAssignment struct {
	id, status, versionID, testID                           string
	revision                                                int64
	availableFrom, dueAt, effectiveDueAt                    *time.Time
	timeLimitSeconds                                        *int
	startedAt, lastActivityAt, nextTimeoutAt, nextAttemptAt *time.Time
	attemptsStarted                                         int
	creditedAttemptID                                       string
	snapshot                                                *testSnapshot
	now                                                     time.Time

	attemptID       string
	attemptRevision int64
	active          *testAttempt
	before          *attemptRecord
	answers         []lockedAnswer
}

// Операция изменяет только загруженное состояние. Возвращает true, если
// требуется запись. Запуск и чтение обрабатывает само хранилище.
type assignmentOperation func(*lockedAssignment, assignmentCommand) (bool, error)

func (s pgAttemptStore) transact(ctx context.Context, owner string, cmd assignmentCommand, apply assignmentOperation) (*assignmentReceipt, error) {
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
		if err != nil {
			return err
		}
		if err := a.load(ctx, tx); err != nil {
			return err
		}
		if err := s.readTime(ctx, tx, a); err != nil {
			return err
		}
		// Таймеры действуют и при повторе ранее принятой команды.
		changed := a.active != nil && a.active.advance(a.now) > 0
		if receipt.replayed || cmd.action == readAttempt {
			// Даже при потере подтверждения возвращаем текущий вопрос,
			// в том числе после смены раздела за время отсутствия.
			changed = a.resume() || changed
		} else {
			refusal = a.check(cmd, changed)
			if refusal == nil && cmd.action == startAttempt {
				if err := s.prepareStart(ctx, tx, a); err != nil {
					return err
				}
				changed = true
			} else if refusal == nil && apply != nil {
				applied, err := apply(a, cmd)
				if err != nil {
					return err
				}
				changed = changed || applied
			}
		}
		// Отказ из-за истёкшего времени не откатывает серверный переход.
		// При любой ошибке записи не возвращаем даже готовое подтверждение.
		if changed {
			if err := a.save(ctx, tx); err != nil {
				return err
			}
		}
		if !receipt.replayed && refusal == nil && cmd.action != readAttempt {
			if !changed {
				return errAttemptData
			}
			if err := cmd.remember(ctx, tx, hash, a); err != nil {
				return err
			}
			receipt.acceptedRevision, receipt.acceptedAttemptID = a.revision, a.attemptID
		}
		a.fillReceipt(&receipt)
		return nil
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
	return nil
}

func lockAssignment(ctx context.Context, tx pgx.Tx, owner, id string) (*lockedAssignment, error) {
	var a lockedAssignment
	err := tx.QueryRow(ctx, `SELECT id::text, status, test_version_id::text, test_id::text, revision,
		available_from, due_at, effective_due_at, time_limit_seconds, started_at, last_activity_at,
		next_timeout_at, next_attempt_at, attempts_started, coalesce(credited_attempt_id::text,'')
		FROM test_assignments WHERE id=$1 AND collaborator_id=$2 FOR UPDATE`, id, owner).
		Scan(&a.id, &a.status, &a.versionID, &a.testID, &a.revision,
			&a.availableFrom, &a.dueAt, &a.effectiveDueAt, &a.timeLimitSeconds, &a.startedAt, &a.lastActivityAt,
			&a.nextTimeoutAt, &a.nextAttemptAt, &a.attemptsStarted, &a.creditedAttemptID)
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
	if a.status != "in_progress" {
		return nil
	}

	// Между попытками активной строки нет. Закрытая история не участвует
	// в блокировках при изменении текущего ответа.
	var r attemptRecord
	var number int
	var sectionStarted, lastActivity *time.Time
	err = tx.QueryRow(ctx, `SELECT id::text, revision, attempt_number, status, started_at, expires_at,
		last_activity_at, issued_count, coalesce(current_section_id::text,''), coalesce(current_position,0),
		section_started_at, section_deadline, data FROM test_assignment_attempts
		WHERE assignment_id=$1 AND status='in_progress' ORDER BY attempt_number FOR UPDATE`, a.id).
		Scan(&a.attemptID, &a.attemptRevision, &number, &r.status, &r.startedAt, &r.expiresAt,
			&lastActivity, &r.issuedCount, &r.currentSectionID, &r.currentPosition, &sectionStarted, &r.sectionDeadline, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		if a.creditedAttemptID != "" {
			return nil
		}
		return errAttemptData
	}
	if err != nil {
		return err
	}
	if sectionStarted == nil || lastActivity == nil || number != a.attemptsStarted || json.Unmarshal(raw, &r.data) != nil {
		return errAttemptData
	}
	r.sectionStartedAt, r.lastActivityAt = *sectionStarted, *lastActivity
	if err := a.lockAnswers(ctx, tx, &r); err != nil {
		return err
	}
	a.active, err = r.restore(snapshot, a.timeLimitSeconds, a.effectiveDueAt)
	if err != nil {
		return err
	}
	// Сравниваем два представления движка. У jsonb могут отличаться
	// пробелы, порядок ключей и формат десятичных чисел.
	a.before, err = a.active.record(r.lastActivityAt, r.data.Legacy)
	return err
}

func (a *lockedAssignment) lockAnswers(ctx context.Context, tx pgx.Tx, r *attemptRecord) error {
	rows, err := tx.Query(ctx, `SELECT id::text, revision, section_id::text, item_id::text, position, section_position,
		question_id::text, question_revision, (max_score*10000)::bigint, coalesce(max_answer_attempts,0), data,
		started_at, answered_at, question_deadline, attempts_used, answer_locked, time_expired,
		answer, is_correct, (score*10000)::bigint FROM test_assignment_answers
		WHERE assignment_id=$1 AND attempt_id=$2 ORDER BY position FOR UPDATE`, a.id, a.attemptID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key lockedAnswer
		var q attemptQuestionRecord
		if err := rows.Scan(&key.id, &key.revision, &q.sectionID, &q.itemID, &q.position, &q.sectionPosition,
			&q.questionID, &q.questionRevision, &q.maxScore, &q.maxAttempts, &q.data,
			&q.startedAt, &q.answeredAt, &q.deadline, &q.attemptsUsed, &q.locked, &q.expired,
			&q.answer, &q.correct, &q.score); err != nil {
			return err
		}
		a.answers = append(a.answers, key)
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
	if a.active != nil {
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
			return a.saveTimeout(ctx, tx, &batch, after)
		}
		batch.Queue(`UPDATE test_assignment_attempts SET last_activity_at=$3, current_section_id=$4,
			current_position=$5, section_started_at=$6, section_deadline=$7, data=$8
			WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision,
			after.lastActivityAt, after.currentSectionID, after.currentPosition, after.sectionStartedAt, after.sectionDeadline, after.data).
			Exec(checkAttemptWrite)
		if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
			return err
		}
	}
	return tx.QueryRow(ctx, `UPDATE test_assignments SET last_activity_at=$3, next_timeout_at=$4
		WHERE id=$1 AND revision=$2 RETURNING revision`,
		a.id, a.revision, a.lastActivityAt, a.nextTimeoutAt).Scan(&a.revision)
}

// Баллы передаются целым числом десятитысячных долей без перехода через float64.
func (a *lockedAssignment) queueAnswers(batch *pgx.Batch, r *attemptRecord) error {
	if len(r.questions) != len(a.answers) {
		return errAttemptData
	}
	for i, q := range r.questions {
		old, key := a.before.questions[i], a.answers[i]
		event := q.attemptsUsed != old.attemptsUsed || !sameAttemptTime(q.answeredAt, old.answeredAt) ||
			!bytes.Equal(q.answer, old.answer)
		if !event && sameAttemptTime(q.startedAt, old.startedAt) && q.locked == old.locked && q.expired == old.expired &&
			(q.score == nil) == (old.score == nil) {
			continue
		}
		batch.Queue(`UPDATE test_assignment_answers SET started_at=$3, question_deadline=$4,
			answered_at=$5, attempts_used=$6, answer_locked=$7, time_expired=$8,
			answer=$9, is_correct=$10, score=$11::bigint / 10000::numeric
			WHERE id=$1 AND revision=$2`, key.id, key.revision, q.startedAt, q.deadline,
			q.answeredAt, q.attemptsUsed, q.locked, q.expired, q.answer, q.correct, q.score).Exec(checkAttemptWrite)
		if event {
			// Блокировка вопроса сериализует нумерацию. Копируем именно
			// принятые БД значения, не передаём ответ в запрос повторно.
			batch.Queue(`INSERT INTO test_answer_attempts (assignment_answer_id, sequence_number,
				attempt_number, event_type, answer, is_correct, score, answered_at)
				SELECT b.id, coalesce((SELECT max(sequence_number) FROM test_answer_attempts
					WHERE assignment_answer_id=b.id), 0)+1,
					CASE WHEN b.max_answer_attempts > 1 THEN b.attempts_used END,
					CASE WHEN b.answer IS NULL THEN 'cleared' ELSE 'submitted' END,
					b.answer, b.is_correct, b.score, coalesce(b.answered_at, $2)
				FROM test_assignment_answers b WHERE b.id=$1`, key.id, a.now).Exec(checkAttemptWrite)
		}
	}
	return nil
}

func checkAttemptWrite(tag pgconn.CommandTag) error {
	if tag.RowsAffected() != 1 {
		return errAttemptData
	}
	return nil
}
