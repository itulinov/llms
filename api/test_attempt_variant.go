package main

import (
	"encoding/json"
	"strings"
	"time"
)

// Для повторной выборки с фиксированным составом достаточно этих двух
// колонок первой попытки в порядке position. Ответы сотрудника не нужны.
type attemptPlacement struct {
	sectionID, itemID string
}

// Поля test_assignment_answers без ключей и редакции самой строки.
// Баллы выражены в десятитысячных долях, nil в answer означает SQL NULL.
type attemptQuestionRecord struct {
	attemptPlacement
	position, sectionPosition int
	questionID                string
	questionRevision          int64
	maxScore                  int64
	maxAttempts               int
	data                      json.RawMessage

	startedAt, answeredAt, deadline *time.Time
	attemptsUsed                    int
	locked, expired                 bool
	answer                          json.RawMessage
	correct                         *bool
	score                           *int64
}

// В data нет текста вариантов, порядка правильного ответа и связей пар.
type attemptOrderData struct {
	SchemaVersion int      `json:"schema_version"`
	OptionIDs     []string `json:"option_ids,omitempty"`
	LeftIDs       []string `json:"left_ids,omitempty"`
	RightIDs      []string `json:"right_ids,omitempty"`
}

func issuedIDs(options []textAnswer) []string {
	ids := make([]string, len(options))
	for i := range options {
		ids[i] = options[i].ID
	}
	return ids
}

func (v *testVariant) questionRecords() ([]attemptQuestionRecord, error) {
	var rows []attemptQuestionRecord
	for _, section := range v.sections {
		for j, item := range section.items {
			data, err := json.Marshal(attemptOrderData{
				SchemaVersion: 1, OptionIDs: issuedIDs(item.options),
				LeftIDs: issuedIDs(item.left), RightIDs: issuedIDs(item.right),
			})
			if err != nil {
				return nil, err
			}
			rows = append(rows, attemptQuestionRecord{
				attemptPlacement: attemptPlacement{section.source.ID, item.source.ID},
				position:         len(rows) + 1, sectionPosition: j + 1,
				questionID: item.source.QuestionID, questionRevision: item.source.QuestionRevision,
				maxScore: item.maxPoints, maxAttempts: item.maxAttempts(), data: data,
			})
		}
	}
	return rows, nil
}

func supportedAttemptSnapshot(s *testSnapshot) bool {
	return s != nil && s.SchemaVersion >= 1 && s.SchemaVersion <= 3 &&
		s.GradingEngineVersion == s.SchemaVersion && len(s.Sections) > 0
}

// Снимок уже проверен parseTestSnapshot. Строки выдачи идут по position,
// а индексы fixedItems должны соответствовать исходному массиву разделов.
func resolveAttemptItems(s *testSnapshot, placements []attemptPlacement) ([][]*snapshotItem, error) {
	sections := make(map[string]int, len(s.Sections))
	for i, section := range s.Sections {
		sections[strings.ToLower(section.ID)] = i
	}
	selected := make([][]*snapshotItem, len(s.Sections))
	offset, previous := 0, 0
	for range s.Sections {
		if offset >= len(placements) {
			return nil, errAttemptData
		}
		i, ok := sections[strings.ToLower(placements[offset].sectionID)]
		part := &s.Sections[i]
		if !ok || part.SortOrder <= previous {
			return nil, errAttemptData
		}
		previous = part.SortOrder
		count := len(part.Items)
		if part.SelectionMode == "random" {
			if part.SelectionCount == nil {
				return nil, errAttemptData
			}
			count = *part.SelectionCount
		}
		if count <= 0 || count > len(part.Items) || count > len(placements)-offset {
			return nil, errAttemptData
		}
		available := make(map[string]*snapshotItem, len(part.Items))
		for j := range part.Items {
			item := &part.Items[j]
			available[strings.ToLower(item.ID)] = item
		}
		selected[i] = make([]*snapshotItem, count)
		for j, p := range placements[offset : offset+count] {
			id := strings.ToLower(p.itemID)
			item := available[id]
			if item == nil || !strings.EqualFold(p.sectionID, part.ID) ||
				(part.OrderMode == "sequential" && j > 0 && item.SortOrder <= selected[i][j-1].SortOrder) {
				return nil, errAttemptData
			}
			selected[i][j] = item
			delete(available, id)
		}
		for _, item := range available {
			if item.IsRequired {
				return nil, errAttemptData
			}
		}
		offset += count
	}
	if offset != len(placements) {
		return nil, errAttemptData
	}
	return selected, nil
}

func restoreVariantSelection(s *testSnapshot, first []attemptPlacement) (variantSelection, error) {
	if !supportedAttemptSnapshot(s) {
		return variantSelection{}, errAttemptData
	}
	selection := variantSelection{snapshot: s}
	if s.Test.Data.attemptSettings().ReselectQuestions {
		return selection, nil
	}
	items, err := resolveAttemptItems(s, first)
	if err != nil {
		return variantSelection{}, err
	}
	selection.fixedItems = items
	return selection, nil
}

// Состав и стоимость восстанавливаются без генератора и состояния движка.
// Порядок вариантов ответа можно заполнить отдельно для нужной страницы.
func restoreIssuedVariant(s *testSnapshot, placements []attemptPlacement) (*testVariant, error) {
	if !supportedAttemptSnapshot(s) {
		return nil, errAttemptData
	}
	items, err := resolveAttemptItems(s, placements)
	if err != nil {
		return nil, err
	}
	v := &testVariant{variantSelection: variantSelection{snapshot: s}, sections: make([]variantSection, len(items))}
	if !s.Test.Data.attemptSettings().ReselectQuestions {
		v.fixedItems = items
	}
	for i, part := range items {
		if v.prepareSection(i, part) != nil {
			return nil, errAttemptData
		}
	}
	v.sortSections()
	return v, nil
}

func restoreAttemptVariant(s *testSnapshot, rows []attemptQuestionRecord, legacy bool) (*testVariant, error) {
	placements := make([]attemptPlacement, len(rows))
	for i := range rows {
		placements[i] = rows[i].attemptPlacement
	}
	v, err := restoreIssuedVariant(s, placements)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, part := range v.sections {
		for j := range part.items {
			item, row := &part.items[j], &rows[n]
			n++
			if row.position != n || row.sectionPosition != j+1 || !item.restoreIssuedQuestion(row, legacy) {
				return nil, errAttemptData
			}
		}
	}
	return v, nil
}

func (item *variantItem) restoreIssuedQuestion(row *attemptQuestionRecord, legacy bool) bool {
	return item.matchesQuestion(row) && row.maxAttempts == item.maxAttempts() && item.restoreOrder(row.orderDocument(legacy))
}

func (item *variantItem) matchesQuestion(row *attemptQuestionRecord) bool {
	return strings.EqualFold(row.questionID, item.source.QuestionID) && row.questionRevision == item.source.QuestionRevision &&
		row.maxScore == item.maxPoints
}

func (row *attemptQuestionRecord) orderDocument(legacy bool) *questionObject {
	o, _, problem := readTestDocument(row.data, "data", 1)
	if problem != nil {
		return nil
	}
	if legacy {
		// Миграция 013 перенесла эти значения в изменяемые колонки.
		// Оставшиеся в неизменяемом JSONB копии быстро устаревают.
		for _, key := range []string{"attempts_used", "answer_locked", "question_deadline", "time_expired"} {
			delete(o.fields, key)
		}
	}
	return o
}

func (item *variantItem) restoreOrder(o *questionObject) bool {
	if o == nil {
		return false
	}
	item.copyAnswers()
	if len(item.options) > 0 {
		return restoreIssuedOrder(o, "option_ids", item.options, item.shuffleOptions()) && o.finish() == nil
	}
	if len(item.left) > 0 {
		return restoreIssuedOrder(o, "left_ids", item.left, true) &&
			restoreIssuedOrder(o, "right_ids", item.right, true) && o.finish() == nil
	}
	return o.finish() == nil
}

func restoreIssuedOrder(o *questionObject, key string, options []textAnswer, shuffled bool) bool {
	var ids []string
	o.readRequired(key, &ids)
	if o.problem != nil || len(ids) != len(options) {
		return false
	}
	issued := indexIssuedAnswers(options)
	for i, id := range ids {
		if !shuffled && !strings.EqualFold(id, options[i].ID) {
			return false
		}
		option, problem := issued.take(&id, key)
		if problem != nil {
			return false
		}
		option.ID = ids[i]
		options[i] = option
	}
	return true
}
