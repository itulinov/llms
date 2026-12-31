package main

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// Одно размещение может быть выдано в нескольких попытках. События
// принадлежат конкретной строке выдачи, даже если item_id совпадает.
const resultEventQuestionSQL = `SELECT ` + attemptQuestionColumns + `, b.id::text,
	(SELECT count(*) FROM test_answer_attempts WHERE assignment_answer_id=b.id)
FROM test_assignment_answers b
WHERE assignment_id=$1 AND attempt_id=$2 AND item_id=$3`

const resultEventsSQL = `SELECT sequence_number, attempt_number, event_type, answered_at,
	answer, is_correct, (score*10000)::bigint
FROM test_answer_attempts WHERE assignment_answer_id=$1
ORDER BY sequence_number LIMIT $2 OFFSET $3`

func (s pgAssignmentStore) resultEventPage(ctx context.Context, path resultPath, q resultPageQuery) (testPage[resultEvent], error) {
	page := testPage[resultEvent]{Items: []resultEvent{}}
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		p, err := readResultProtocol(ctx, tx, path, nil)
		if err != nil {
			return err
		}
		var row attemptQuestionRecord
		var answerID string
		err = tx.QueryRow(ctx, resultEventQuestionSQL, path.id, path.attemptID, path.itemID).
			Scan(append(row.scanFields(), &answerID, &page.Total)...)
		if err != nil {
			return err
		}
		item, _, err := p.restoreQuestion(&row)
		if err != nil {
			return err
		}
		if int64(q.offset) >= page.Total {
			return nil
		}
		rows, err := tx.Query(ctx, resultEventsSQL, answerID, q.limit, q.offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event resultEvent
			var raw json.RawMessage
			var score *int64
			if err := rows.Scan(&event.SequenceNumber, &event.AttemptNumber, &event.EventType,
				&event.AnsweredAt, &raw, &event.IsCorrect, &score); err != nil {
				return err
			}
			if err := event.restore(item, p.legacy, raw, score); err != nil {
				return err
			}
			page.Items = append(page.Items, event)
		}
		return rows.Err()
	})
	return page, err
}

// Номер расходуемой отправки берём из события. При очистке и при
// переносе с 012 он отсутствует независимо от порядкового номера.
func (e *resultEvent) restore(item *variantItem, legacy bool, raw json.RawMessage, score *int64) error {
	if score != nil {
		points := pointsForPlayer(*score)
		e.Score = &points
	}
	switch e.EventType {
	case "cleared":
		// Пустой ответ, отсутствие оценки и номера гарантирует CHECK таблицы.
		return nil
	case "legacy":
		grade, ok := item.readLegacyAnswer(raw)
		if !legacy || !ok {
			return errResultData
		}
		e.Answer = grade.answer
	case "submitted":
		grade, ok := readStoredAnswer(item, raw)
		if !ok || e.IsCorrect == nil || *grade.correct != *e.IsCorrect || score == nil || grade.score != *score {
			return errResultData
		}
		limit := item.maxAttempts()
		if (limit > 1) != (e.AttemptNumber != nil) || e.AttemptNumber != nil && *e.AttemptNumber > limit {
			return errResultData
		}
		e.Answer = grade.answer
	default:
		return errResultData
	}
	return nil
}
