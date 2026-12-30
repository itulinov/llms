package main

import (
	"bytes"

	"github.com/jackc/pgx/v5"
)

// Владелец, редакция и UUID активной попытки уже проверены под блокировкой.
// При переходе открываем целевой вопрос в той же транзакции, что и ответ.
// Возврат к ранее выданному вопросу не запускает его таймер заново.
func (a *lockedAssignment) submit(cmd attemptCommand) error {
	if a.active == nil {
		return errAttemptClosed
	}
	if problem := a.active.submit(cmd, a.now); problem != nil {
		return problem
	}
	a.lastActivityAt = &a.now
	if cmd.action == moveQuestion {
		a.active.issueQuestion(a.now)
	}
	return nil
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
