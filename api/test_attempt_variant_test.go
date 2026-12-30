package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func storedSnapshot(t *testing.T, version int) *testSnapshot {
	t.Helper()
	var s *testSnapshot
	switch version {
	case 1:
		s = variantSnapshot(t)
	case 2:
		var problem *testError
		s, problem = parseTestSnapshot(snapshotJSONV2(t, true))
		if problem != nil {
			t.Fatal(problem)
		}
	case 3:
		s = variantSnapshotV3(t, false)
	}
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	// Регистр UUID в JSONB у вариантов ответа сохраняется в отличие от колонок uuid.
	first.Items[0].Question.Data.Answers[0].(*choiceAnswer).ID = strings.ToUpper(answerID1)
	s, problem := parseTestSnapshot(builderJSON(t, s))
	if problem != nil || s.SchemaVersion != version || s.GradingEngineVersion != version {
		t.Fatalf("ошибка подготовки версии %d: %v", version, problem)
	}
	return s
}

func storedVariant(t *testing.T, s *testSnapshot) (*testVariant, []attemptQuestionRecord) {
	t.Helper()
	v, problem := buildTestVariant(s, rotateVariant)
	if problem != nil {
		t.Fatal(problem)
	}
	rows, err := v.questionRecords()
	if err != nil {
		t.Fatal(err)
	}
	return v, rows
}

func TestAttemptVariantRoundTrip(t *testing.T) {
	for _, version := range []int{1, 2, 3} {
		s := storedSnapshot(t, version)
		before := builderJSON(t, s)
		v, rows := storedVariant(t, s)
		if len(rows) != 6 || rows[3].position != 4 || rows[3].sectionPosition != 1 ||
			rows[0].maxScore != 999999999999 || rows[5].maxScore != 98765 {
			t.Fatalf("версия %d: неверные позиции или стоимость", version)
		}
		limits := [][]int{{1, 1, 1}, {1, 73, 3}, {2, 73, 1}}
		if !slices.Equal([]int{rows[0].maxAttempts, rows[2].maxAttempts, rows[3].maxAttempts}, limits[version-1]) {
			t.Fatalf("версия %d: неверный источник лимита ответов", version)
		}
		for i, row := range rows {
			var data attemptOrderData
			if json.Unmarshal(row.data, &data) != nil || data.SchemaVersion != 1 ||
				!bytes.Equal(row.data, builderJSON(t, data)) || row.answer != nil || row.startedAt != nil || row.deadline != nil {
				t.Fatalf("в выдачу %d попали посторонние поля или состояние ответа", i)
			}
		}
		if !bytes.Contains(rows[0].data, []byte(strings.ToUpper(answerID1))) ||
			string(rows[2].data) != `{"schema_version":1}` || string(rows[3].data) != `{"schema_version":1}` {
			t.Fatal("потерян регистр UUID или записаны эталоны текста и числа")
		}
		restored, err := restoreAttemptVariant(s, rows, false)
		if err != nil || !reflect.DeepEqual(v, restored) || !bytes.Equal(before, builderJSON(t, s)) {
			t.Fatalf("версия %d: вариант изменился при восстановлении: %v", version, err)
		}
	}
}

func TestAttemptFirstSelection(t *testing.T) {
	for _, reselect := range []bool{false, true} {
		s := variantSnapshotV3(t, reselect)
		slices.Reverse(s.Sections)
		first, rows := storedVariant(t, s)
		var ids []attemptPlacement
		if !reselect {
			for _, row := range rows {
				ids = append(ids, row.attemptPlacement)
			}
		}
		selection, err := restoreVariantSelection(s, ids)
		if err != nil || (selection.fixedItems == nil) != reselect {
			t.Fatalf("не удалось восстановить состав первой попытки: %v", err)
		}
		next, problem := selection.buildVariant(keepVariantOrder)
		if problem != nil {
			t.Fatal(problem)
		}
		selected := func(v *testVariant) []string {
			var ids []string
			for _, item := range v.sections[0].items {
				ids = append(ids, item.source.ID)
			}
			slices.Sort(ids)
			return ids
		}
		if slices.Equal(selected(first), selected(next)) == reselect ||
			reflect.DeepEqual(first.sections[1].items[1].left, next.sections[1].items[1].left) {
			t.Fatal("повторная выборка или новое перемешивание ответов не выполнены по настройкам")
		}
		restored, err := restoreAttemptVariant(s, rows, false)
		if err != nil || !reflect.DeepEqual(restored.sections, first.sections) {
			t.Fatalf("нарушен фактический порядок первого варианта: %v", err)
		}
		if !reselect {
			// В выборке два необязательных вопроса вместо обязательного.
			for i := range ids[:2] {
				ids[i].itemID = s.Sections[1].Items[i+1].ID
			}
			if _, err := restoreVariantSelection(s, ids); err != errAttemptData {
				t.Fatal("допущен повторный запуск без обязательного вопроса")
			}
		}
	}
}

func TestAttemptVariantRejectsCorruption(t *testing.T) {
	s := storedSnapshot(t, 3)
	_, rows := storedVariant(t, s)
	wrongIDs := func(ids ...string) json.RawMessage {
		return builderJSON(t, attemptOrderData{SchemaVersion: 1, OptionIDs: ids})
	}
	for name, mutate := range map[string]func([]attemptQuestionRecord){
		"ForeignSection":   func(r []attemptQuestionRecord) { r[1].sectionID = r[3].sectionID },
		"ReversedSections": func(r []attemptQuestionRecord) { copy(r, append(slices.Clone(r[3:]), r[:3]...)) },
		"DuplicateItem":    func(r []attemptQuestionRecord) { r[1].itemID = r[0].itemID },
		"ForeignItem":      func(r []attemptQuestionRecord) { r[1].itemID = answerID1 },
		"WrongOrder":       func(r []attemptQuestionRecord) { r[0].itemID, r[1].itemID = r[1].itemID, r[0].itemID },
		"Question":         func(r []attemptQuestionRecord) { r[0].questionID = r[1].questionID },
		"Revision":         func(r []attemptQuestionRecord) { r[2].questionRevision++ },
		"MaxScore":         func(r []attemptQuestionRecord) { r[0].maxScore-- },
		"MaxAttempts":      func(r []attemptQuestionRecord) { r[3].maxAttempts = 3 },
		"Position":         func(r []attemptQuestionRecord) { r[3].position = 1 },
		"SectionPosition":  func(r []attemptQuestionRecord) { r[3].sectionPosition = 4 },
		"UnknownVersion":   func(r []attemptQuestionRecord) { r[2].data = []byte(`{"schema_version":2}`) },
		"Malformed":        func(r []attemptQuestionRecord) { r[2].data = []byte("{") },
		"MissingOptions":   func(r []attemptQuestionRecord) { r[0].data = r[2].data },
		"NoShuffle":        func(r []attemptQuestionRecord) { r[1].data = r[0].data },
		"DuplicateUUID":    func(r []attemptQuestionRecord) { r[0].data = wrongIDs(answerID1, strings.ToUpper(answerID1)) },
		"ExtraUUID":        func(r []attemptQuestionRecord) { r[5].data = wrongIDs(answerID1, answerID2, answerID3) },
		"ForeignUUID":      func(r []attemptQuestionRecord) { r[5].data = wrongIDs(answerID1, answerID3) },
		"InvalidUUID":      func(r []attemptQuestionRecord) { r[5].data = wrongIDs(answerID1, "oops") },
		"ExtraField":       func(r []attemptQuestionRecord) { r[2].data = r[0].data },
		"Side": func(r []attemptQuestionRecord) {
			r[4].data = bytes.Replace(r[4].data, []byte(answerID2), []byte(answerID3), 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := slices.Clone(rows)
			mutate(bad)
			if v, err := restoreAttemptVariant(s, bad, false); err != errAttemptData || v != nil {
				t.Fatalf("принят повреждённый вариант: %v", err)
			}
		})
	}
	for _, bad := range [][]attemptQuestionRecord{nil, rows[:3], rows[:5], append(slices.Clone(rows), rows[0])} {
		if _, err := restoreAttemptVariant(s, bad, false); err != errAttemptData {
			t.Fatalf("принят вариант из %d вопросов", len(bad))
		}
	}
	s.GradingEngineVersion++
	if _, err := restoreAttemptVariant(s, rows, false); err != errAttemptData {
		t.Fatal("принята несовместимая версия проверки")
	}
}

func TestAttemptOrderKeepsIssuedCase(t *testing.T) {
	s := storedSnapshot(t, 1)
	v, rows := storedVariant(t, s)
	for _, i := range []int{4, 5} {
		rows[i].data = bytes.ReplaceAll(rows[i].data, []byte(answerID2), []byte(strings.ToUpper(answerID2)))
	}
	restored, err := restoreAttemptVariant(s, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{1, 2} {
		original := v.sections[1].items[i]
		item := &restored.sections[1].items[i]
		if !bytes.Contains(builderJSON(t, questionForPlayer(item)), []byte(strings.ToUpper(answerID2))) ||
			bytes.Contains(builderJSON(t, questionForPlayer(&original)), []byte(strings.ToUpper(answerID2))) {
			t.Fatal("потерян регистр при выдаче или изменён исходный вариант")
		}
		raw := builderJSON(t, correctTestAnswers(&original.source.Question)[0])
		checkTestGrade(t, item, string(raw), true)
	}
	if _, err := restoreVariantSelection(nil, nil); err != errAttemptData {
		t.Fatal("запуск без снимка публикации")
	}
}
