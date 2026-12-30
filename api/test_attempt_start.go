package main

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s pgAttemptStore) start(ctx context.Context, owner, id, requestID string, revision int64) (*assignmentReceipt, error) {
	cmd := assignmentCommand{assignmentID: id, requestID: requestID, expectedRevision: revision,
		attemptCommand: attemptCommand{action: startAttempt}}
	return s.transact(ctx, owner, cmd)
}

func (a *lockedAssignment) attemptLimit() *int {
	if a.timeLimitSeconds != nil {
		return a.timeLimitSeconds
	}
	return a.snapshot.Test.TimeLimitSeconds
}

// Период из публикации ограничивает любой срок, включая продление,
// и всегда отсчитывается от первого запуска назначения.
func (test *snapshotTest) assignmentDueAt(firstStart time.Time, dueAt *time.Time) (*time.Time, *testError) {
	due := attemptDeadlineTime(dueAt)
	if dueAt != nil && (due == nil || due.Year() < 1 || due.Year() > 9999) {
		return nil, errAttemptData
	}
	if test.Data.SchemaVersion == 2 && test.CompletionPeriodDays != nil {
		end, problem := completionPeriodEnd(firstStart, *test.CompletionPeriodDays)
		if problem != nil {
			return nil, problem
		}
		if due == nil || end.Before(*due) {
			due = &end
		}
	}
	return due, nil
}

func (a *lockedAssignment) firstDueAt() (*time.Time, error) {
	if a.availableFrom != nil && a.now.Before(*a.availableFrom) {
		return nil, invalidTestField("available_from", "Назначение ещё недоступно")
	}
	test := &a.snapshot.Test
	due, problem := test.assignmentDueAt(a.now, a.dueAt)
	if problem != nil {
		return nil, problem
	}
	before, problem := storedAttemptStartBefore(due, test.Data.DeadlinePolicy, a.attemptLimit())
	if problem != nil {
		return nil, problem
	}
	if due != nil && !a.now.Before(before) {
		return nil, invalidTestField("due_at", "Срок запуска попытки истёк")
	}
	return due, nil
}

func (a *lockedAssignment) repeatSelection(ctx context.Context, tx pgx.Tx) (variantSelection, error) {
	var first []attemptPlacement
	if !a.series.settings.ReselectQuestions {
		rows, err := tx.Query(ctx, `SELECT b.section_id::text, b.item_id::text
			FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
			WHERE p.assignment_id=$1 AND p.attempt_number=1 AND p.status='completed' ORDER BY b.position`, a.id)
		if err != nil {
			return variantSelection{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var item attemptPlacement
			if err := rows.Scan(&item.sectionID, &item.itemID); err != nil {
				return variantSelection{}, err
			}
			first = append(first, item)
		}
		if err := rows.Err(); err != nil {
			return variantSelection{}, err
		}
	}
	return restoreVariantSelection(a.snapshot, first)
}

func (s pgAttemptStore) prepareStart(ctx context.Context, tx pgx.Tx, a *lockedAssignment) error {
	shuffle := s.shuffle
	if shuffle == nil {
		shuffle = rand.Shuffle
	}
	var v *testVariant
	var problem *testError
	first := a.status == "assigned"
	if first {
		if _, err := a.firstDueAt(); err != nil {
			return err
		}
		v, problem = buildTestVariant(a.snapshot, shuffle)
	} else {
		selection, err := a.repeatSelection(ctx, tx)
		if err != nil {
			return err
		}
		v, problem = selection.buildVariant(shuffle)
	}
	if problem != nil {
		return problem
	}
	// Пока формировался вариант, окно запуска могло закрыться. Все сроки
	// и первая выдача отсчитываются от одного момента после подготовки.
	if err := s.readTime(ctx, tx, a); err != nil {
		return err
	}
	if a.advance() {
		return errAssignmentRevision
	}
	if first {
		due, err := a.firstDueAt()
		if err != nil {
			return err
		}
		a.effectiveDueAt = due
	} else if a.series.phase(false, a.now) != assignmentReady {
		return errNextAttemptUnavailable
	}
	a.active = newTestAttempt(v, a.now, a.attemptLimit(), attemptDeadlineTime(a.effectiveDueAt))
	if _, err := a.resultValidUntil(a.active.latestFinish(a.now)); err != nil {
		return err
	}
	a.status, a.lastActivityAt = "in_progress", &a.now
	a.attemptsStarted++
	a.active.issueQuestion(a.now)
	return nil
}

// Если ограничены все разделы, их суммарный срок тоже ограничивает попытку.
// Для бессрочной попытки до запуска можно проверить только текущий момент.
func (a *testAttempt) latestFinish(start time.Time) time.Time {
	end := start
	for _, section := range a.variant.sections {
		next := attemptTimeLimit(end, section.source.TimeLimitSeconds)
		if a.testDeadline != nil && (next == nil || !next.Before(*a.testDeadline)) {
			return *a.testDeadline
		}
		if next == nil {
			return start
		}
		end = *next
	}
	return end
}

func (a *lockedAssignment) insertAttempt(ctx context.Context, tx pgx.Tx, r *attemptRecord) error {
	// Переход assigned → in_progress заполняет кадровый снимок триггером.
	// Все вопросы и команда должны попасть в ту же транзакцию.
	err := tx.QueryRow(ctx, `UPDATE test_assignments SET status='in_progress', attempts_started=$3,
		started_at=coalesce(started_at,$4), last_activity_at=$4, effective_due_at=$5, expires_at=$6,
		next_timeout_at=$7, next_attempt_at=NULL
		WHERE id=$1 AND revision=$2 AND status IN ('assigned','in_progress') RETURNING revision`,
		a.id, a.revision, a.attemptsStarted, r.startedAt, r.effectiveDueAt, r.expiresAt, a.nextTimeoutAt).Scan(&a.revision)
	if err != nil {
		return err
	}
	// guard_test_attempt копирует только что записанный effective_due_at
	// в новую попытку. Тот же INSERT работает и при подготовке данных на 013.
	err = tx.QueryRow(ctx, `INSERT INTO test_assignment_attempts (assignment_id, attempt_number,
		started_at, last_activity_at, expires_at, issued_count, current_section_id, current_position,
		section_started_at, section_deadline, data)
		VALUES ($1,$2,$3,$3,$4,$5,$6,$7,$3,$8,$9) RETURNING id::text, revision`,
		a.id, a.attemptsStarted, r.startedAt, r.expiresAt, r.issuedCount, r.currentSectionID,
		r.currentPosition, r.sectionDeadline, r.data).Scan(&a.attemptID, &a.attemptRevision)
	if err != nil {
		return err
	}
	var batch pgx.Batch
	for _, q := range r.questions {
		batch.Queue(`INSERT INTO test_assignment_answers (assignment_id, attempt_id, question_id,
			question_revision, section_id, item_id, position, section_position, max_score,
			max_answer_attempts, data, started_at, question_deadline)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::bigint/10000::numeric,$10,$11,$12,$13)`,
			a.id, a.attemptID, q.questionID, q.questionRevision, q.sectionID, q.itemID, q.position,
			q.sectionPosition, q.maxScore, q.maxAttempts, q.data, q.startedAt, q.deadline).Exec(checkAttemptWrite)
	}
	return tx.SendBatch(ctx, &batch).Close()
}
