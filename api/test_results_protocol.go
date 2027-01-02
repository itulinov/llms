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
const resultProtocolColumns = `SELECT to_jsonb(summary), p.data,
	p.last_activity_at, p.current_position IS NULL,
	(SELECT jsonb_agg(jsonb_build_array(section_id,item_id) ORDER BY position)
	 FROM test_assignment_answers WHERE assignment_id=a.id AND attempt_id=p.id)`

const answerClearedSQL = `b.answer IS NULL AND coalesce((SELECT event_type='cleared' FROM test_answer_attempts
		WHERE assignment_answer_id=b.id ORDER BY sequence_number DESC LIMIT 1), false)`

const resultClearedSQL = ", " + answerClearedSQL

const resultQuestionsFrom = `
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

// В Portal публикация уже прочитана для проверки доступа. В Admin
// получаем её вместе с документом выбранной попытки.
func readResultProtocol(ctx context.Context, tx pgx.Tx, path resultPath, snapshot *testSnapshot) (*resultProtocol, error) {
	var a resultAttempt
	var data attemptData
	var pub testPublication
	var raw json.RawMessage
	var ids [][2]string
	var noPosition bool
	var p resultProtocol
	query := resultProtocolColumns
	fields := []any{&a, &data, &p.lastActivity, &noPosition, &ids}
	if snapshot == nil {
		query += ", v.test_id::text, v.source_revision, v.data"
		fields = append(fields, &pub.TestID, &pub.SourceRevision, &raw)
	}
	err := tx.QueryRow(ctx, query+" "+resultAttemptFrom, path.id, path.attemptID).Scan(fields...)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		var problem *testError
		snapshot, problem = pub.readSnapshot(raw)
		if problem != nil {
			return nil, errResultData
		}
	}
	if a.IssuedCount != len(ids) {
		return nil, errResultData
	}
	p.attemptID, p.legacy = a.ID, data.Legacy
	if noPosition {
		if !data.closedBefore013() {
			return nil, errResultData
		}
		p.items, err = legacyProtocolItems(snapshot, ids)
		return &p, err
	}
	if p.lastActivity == nil || p.lastActivity.Before(a.StartedAt) || p.lastActivity.After(a.FinishedAt) {
		return nil, errResultData
	}
	placements := make([]attemptPlacement, len(ids))
	for i, pair := range ids {
		placements[i] = attemptPlacement{pair[0], pair[1]}
	}
	v, err := restoreIssuedVariant(snapshot, placements)
	if err != nil {
		return nil, errResultData
	}
	counts := make(map[string]resultSectionCounts, len(v.sections))
	for _, part := range v.sections {
		counts[strings.ToLower(part.source.ID)] = resultSectionCounts{Issued: len(part.items), MaxPoints: part.maxPoints}
	}
	sections, err := a.sections(snapshot.Sections, data, counts, false)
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
	var page testPage[resultQuestion]
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		p, err := readResultProtocol(ctx, tx, path, nil)
		if err != nil {
			return err
		}
		page, err = readResultQuestions(ctx, tx, path, q, p, true, p.question)
		return err
	})
	return page, err
}

// Состав страницы в Admin и Portal одинаков. Только в Admin нужен
// последний тип события для отличия очистки от пропуска.
func readResultQuestions[T any](ctx context.Context, tx pgx.Tx, path resultPath, q resultPageQuery,
	p *resultProtocol, withClears bool, render func(*attemptQuestionRecord, bool) (T, error)) (testPage[T], error) {
	page := testPage[T]{Items: []T{}}
	for key := range p.items {
		if q.sectionID == "" || key.sectionID == q.sectionID {
			page.Total++
		}
	}
	if int64(q.offset) >= page.Total {
		return page, nil
	}
	query := "SELECT " + attemptQuestionColumns
	if withClears {
		query += resultClearedSQL
	}
	rows, err := tx.Query(ctx, query+resultQuestionsFrom, path.id, path.attemptID, q.sectionID, q.limit, q.offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var row attemptQuestionRecord
		var cleared bool
		fields := row.scanFields()
		if withClears {
			fields = append(fields, &cleared)
		}
		if err := rows.Scan(fields...); err != nil {
			return page, err
		}
		item, err := render(&row, cleared)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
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

func (p *resultProtocol) review(row *attemptQuestionRecord, settings testResults) (playerReview, error) {
	item, grade, err := p.restoreQuestion(row)
	if err != nil {
		return playerReview{}, err
	}
	review := reviewForPlayer(item, grade, settings)
	// У перенесённого ответа может отсутствовать оценка. Это не пропуск.
	if row.answer != nil && row.correct == nil {
		review.Feedback = ""
	}
	return review, nil
}

func (p *resultProtocol) question(row *attemptQuestionRecord, cleared bool) (resultQuestion, error) {
	review, err := p.review(row, testResults{ShowCorrectAnswers: true, ShowFeedback: true})
	if err != nil {
		return resultQuestion{}, err
	}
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

func (item *variantItem) restoreLegacyOrder(row *attemptQuestionRecord) bool {
	order := row.orderDocument(true)
	return order != nil && item.matchesQuestion(row) && (row.maxAttempts == 0 || row.maxAttempts == item.maxAttempts()) &&
		(len(order.fields) == 0 || item.restoreOrder(order))
}

func (item *variantItem) restoreLegacyQuestion(row *attemptQuestionRecord) (gradedAnswer, bool) {
	if !item.restoreLegacyOrder(row) {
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
