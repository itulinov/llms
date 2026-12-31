package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Для проверки случайной выборки нужны все размещения в порядке выдачи.
// Документы ответов и порядок вариантов читаем только для выбранной страницы.
const resultProtocolSQL = `SELECT to_jsonb(summary), p.data, v.test_id::text, v.source_revision, v.data,
	p.last_activity_at, p.current_position IS NULL,
	(SELECT jsonb_agg(jsonb_build_array(section_id,item_id) ORDER BY position)
	 FROM test_assignment_answers WHERE assignment_id=a.id AND attempt_id=p.id)
` + resultAttemptFrom

const resultQuestionsSQL = `SELECT ` + attemptQuestionColumns + `,
	answer IS NULL AND coalesce((SELECT event_type='cleared' FROM test_answer_attempts
		WHERE assignment_answer_id=b.id ORDER BY sequence_number DESC LIMIT 1), false)
FROM test_assignment_answers b
WHERE assignment_id=$1 AND attempt_id=$2 AND ($3='' OR section_id=nullif($3,'')::uuid)
ORDER BY position LIMIT $4 OFFSET $5`

type protocolItem struct {
	item                      *variantItem
	section                   *resultSection
	position, sectionPosition int
}

type resultProtocol struct {
	attemptID    string
	lastActivity *time.Time
	legacy       bool
	items        map[attemptPlacement]protocolItem
}

func readResultProtocol(ctx context.Context, tx pgx.Tx, path resultPath) (*resultProtocol, error) {
	var a resultAttempt
	var data attemptData
	var pub testPublication
	var raw json.RawMessage
	var ids [][2]string
	var noPosition bool
	var p resultProtocol
	err := tx.QueryRow(ctx, resultProtocolSQL, path.id, path.attemptID).Scan(
		&a, &data, &pub.TestID, &pub.SourceRevision, &raw, &p.lastActivity, &noPosition, &ids)
	if err != nil {
		return nil, err
	}
	snapshot, problem := pub.readSnapshot(raw)
	if problem != nil || a.IssuedCount != len(ids) {
		return nil, errResultData
	}
	p.attemptID, p.legacy = a.ID, data.Legacy
	// У закрытых до миграции 013 попыток может не быть ни одной строки
	// выдачи. У продолженных после миграции уже есть обычные итоги разделов.
	if noPosition {
		if !data.Legacy || len(data.Results) != 0 || len(data.Sections) != 0 {
			return nil, errResultData
		}
		p.items, err = legacyProtocolItems(snapshot, ids)
		if err != nil {
			return nil, err
		}
		return &p, nil
	}
	if p.lastActivity == nil || p.lastActivity.Before(a.StartedAt) || p.lastActivity.After(a.FinishedAt) || len(data.Results) == 0 {
		return nil, errResultData
	}
	placements := make([]attemptPlacement, len(ids))
	counts := make(map[string]resultSectionCounts)
	for i, pair := range ids {
		placements[i] = attemptPlacement{pair[0], pair[1]}
		n := counts[pair[0]]
		n.Issued++
		counts[pair[0]] = n
	}
	v, err := restoreIssuedVariant(snapshot, placements)
	if err != nil {
		return nil, errResultData
	}
	sections, err := a.sections(snapshot.Sections, data, counts)
	if err != nil {
		return nil, err
	}
	p.items = make(map[attemptPlacement]protocolItem, len(ids))
	n := 0
	for i, part := range v.sections {
		for j := range part.items {
			p.items[placements[n]] = protocolItem{&part.items[j], &sections[i], n + 1, j + 1}
			n++
		}
	}
	return &p, nil
}

// В неполном варианте известны только фактически перенесённые размещения.
// Не достраиваем отсутствующие вопросы или позиции по порядку публикации.
func legacyProtocolItems(s *testSnapshot, ids [][2]string) (map[attemptPlacement]protocolItem, error) {
	items := make(map[attemptPlacement]protocolItem, len(ids))
	for _, pair := range ids {
		items[attemptPlacement{pair[0], pair[1]}] = protocolItem{}
	}
	found := 0
	for _, part := range s.Sections {
		for i := range part.Items {
			src := &part.Items[i]
			key := attemptPlacement{strings.ToLower(part.ID), strings.ToLower(src.ID)}
			if _, issued := items[key]; !issued {
				continue
			}
			points, ok := scaledQuestionNumber([]byte(src.EffectivePoints), 12, 4)
			if !ok {
				return nil, errResultData
			}
			items[key] = protocolItem{item: &variantItem{source: src, maxPoints: points}}
			found++
		}
	}
	if found != len(ids) {
		return nil, errResultData
	}
	return items, nil
}

func (s pgAssignmentStore) resultQuestionPage(ctx context.Context, path resultPath, q resultPageQuery) (testPage[resultQuestion], error) {
	page := testPage[resultQuestion]{Items: []resultQuestion{}}
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		p, err := readResultProtocol(ctx, tx, path)
		if err != nil {
			return err
		}
		for key := range p.items {
			if q.sectionID == "" || key.sectionID == q.sectionID {
				page.Total++
			}
		}
		if int64(q.offset) >= page.Total {
			return nil
		}
		rows, err := tx.Query(ctx, resultQuestionsSQL, path.id, path.attemptID, q.sectionID, q.limit, q.offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row attemptQuestionRecord
			var cleared bool
			if err := rows.Scan(append(row.scanFields(), &cleared)...); err != nil {
				return err
			}
			item, err := p.question(&row, cleared)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, item)
		}
		return rows.Err()
	})
	return page, err
}

// Для протокола и истории одинаково проверяем фактическую выдачу,
// время и последний принятый ответ. Решение нужно только в протоколе.
func (p *resultProtocol) restoreQuestion(row *attemptQuestionRecord) (*variantItem, gradedAnswer, error) {
	slot, ok := p.items[row.attemptPlacement]
	if !ok {
		return nil, gradedAnswer{}, errResultData
	}
	item := slot.item
	var grade gradedAnswer
	if slot.section == nil {
		grade, ok = item.restoreLegacyQuestion(row)
	} else {
		if row.position != slot.position || row.sectionPosition != slot.sectionPosition ||
			!item.restoreIssuedQuestion(row, p.legacy) || !slot.validTime(row, *p.lastActivity) {
			return nil, gradedAnswer{}, errResultData
		}
		grade, ok = row.restoreAnswer(item)
	}
	if !ok {
		return nil, gradedAnswer{}, errResultData
	}
	grade.correct = row.correct
	return item, grade, nil
}

func (p *resultProtocol) question(row *attemptQuestionRecord, cleared bool) (resultQuestion, error) {
	item, grade, err := p.restoreQuestion(row)
	if err != nil {
		return resultQuestion{}, err
	}
	review := reviewForPlayer(item, grade, testResults{ShowCorrectAnswers: true, ShowFeedback: true})
	out := resultQuestion{
		playerQuestion: review.playerQuestion, playerSolution: *review.playerSolution, Feedback: review.Feedback,
		AttemptID: p.attemptID, SectionID: row.sectionID, Position: row.position, SectionPosition: row.sectionPosition,
		QuestionID: row.questionID, QuestionRevision: row.questionRevision, StartedAt: row.startedAt,
		AnsweredAt: row.answeredAt, QuestionDeadline: row.deadline, AttemptsUsed: row.attemptsUsed,
		Cleared: cleared, TimeExpired: row.expired, MaxScore: pointsForPlayer(row.maxScore),
	}
	out.MaxAttempts = row.maxAttempts
	if row.score != nil {
		score := pointsForPlayer(*row.score)
		out.Score = &score
	}
	if row.answer != nil && row.correct == nil {
		out.Feedback = ""
	}
	return out, nil
}

func (slot protocolItem) validTime(row *attemptQuestionRecord, lastActivity time.Time) bool {
	if row.score == nil {
		return false
	}
	if row.startedAt == nil {
		return row.unopened()
	}
	s := slot.section
	if s.StartedAt == nil {
		return false
	}
	part := attemptSection{startedAt: *s.StartedAt, finishedAt: *s.FinishedAt}
	var end *time.Time
	if *s.FinishReason != attemptSubmitted {
		end = s.FinishedAt
	}
	_, ok := row.restoreQuestionTime(slot.item, &part, end, lastActivity)
	return ok
}

func (item *variantItem) restoreLegacyQuestion(row *attemptQuestionRecord) (gradedAnswer, bool) {
	order := row.orderDocument(true)
	if order == nil || !item.matchesQuestion(row) || row.maxAttempts != 0 && row.maxAttempts != item.maxAttempts() {
		return gradedAnswer{}, false
	}
	if len(order.fields) != 0 && !item.restoreOrder(order) {
		return gradedAnswer{}, false
	}
	if row.answer == nil {
		return gradedAnswer{}, true
	}
	return item.readLegacyAnswer(row.answer)
}

// На схеме 012 порядок мог отсутствовать. Проверяем UUID по копии
// набора из публикации, не выдавая его как фактический порядок.
func (item variantItem) readLegacyAnswer(raw json.RawMessage) (gradedAnswer, bool) {
	if item.options == nil && item.left == nil {
		item.copyAnswers()
	}
	return readStoredAnswer(&item, raw)
}
