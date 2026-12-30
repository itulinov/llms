package main

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestStructureDiffUnchanged(t *testing.T) {
	saved := checkBuilderInput(t, []byte(builderInputJSON), "").Sections
	next := checkBuilderInput(t, []byte(builderInputJSON), "").Sections
	info := &TestQuestionInfo{QuestionTitle: "Новое название", QuestionRevision: 7}
	saved[0].Items[0].TestQuestionInfo = info
	*saved[0].Items[0].Points = "1.2500"
	saved[0].Items[0].Data["extra"] = []byte(`{"n": 9007199254740993, "label": "a  b"}`)
	next[0].Items[0].Data["extra"] = []byte(`{"n":9007199254740993,"label":"a  b"}`)
	slices.Reverse(next[0].Items)
	percent := testNumber("6525e-2")
	next[0].PassingPercent = &percent

	changes, err := diffTestStructure(saved, next)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{saved[0].Items[0].QuestionID, saved[0].Items[1].QuestionID}
	slices.Sort(changes.questionIDs)
	if !reflect.DeepEqual(*changes, testStructureChanges{questionIDs: ids}) {
		t.Fatalf("вычисляемые сведения или порядок в массиве изменили состав: %+v", changes)
	}
	if saved[0].Items[0].TestQuestionInfo != info || next[0].Items[0].QuestionID != ids[1] {
		t.Fatal("сравнение изменило исходную или входящую карточку")
	}
}

func TestBuilderExtendedComparisons(t *testing.T) {
	a, b := testNumber("99999999999999.9999"), testNumber("999999999999999999e-4")
	compare := func(want bool) {
		t.Helper()
		if sameTestFields(testInput{PassingPoints: &a}, testInput{PassingPoints: &b}) != want ||
			sameTestSection(testSection{PassingPoints: &a}, testSection{PassingPoints: &b}) != want {
			t.Errorf("сравнение порогов %s и %s, ожидалось %t", a, b, want)
		}
	}
	compare(true)
	b = "99999999999999.9998"
	compare(false)
	a, b = "0.0000", "0"
	compare(true)
	if sameTestFields(testInput{}, testInput{PassingPoints: &a}) ||
		sameTestSection(testSection{}, testSection{PassingPoints: &b}) {
		t.Fatal("незаданный порог совпал с нулевым")
	}

	first, second := 1, 1
	x := testPlacement{testItem: testItem{MaxAnswerAttempts: &first}}
	y := testPlacement{testItem: testItem{MaxAnswerAttempts: &second}}
	if !sameTestPlacement(x, y) || sameTestPlacement(x, testPlacement{}) {
		t.Fatal("индивидуальная попытка и наследование должны различаться")
	}
	second++
	if sameTestPlacement(x, y) {
		t.Fatal("изменение только лимита попыток ответа не замечено")
	}
}

func TestStructureDiffMoveReplaceDelete(t *testing.T) {
	saved := checkBuilderInput(t, []byte(builderInputJSON), "").Sections
	first, second := saved[0].Items[0], saved[0].Items[1]
	removed := testItem{ID: answerID1, QuestionID: answerID2, SortOrder: 3}
	saved[0].Items = append(saved[0].Items, removed)

	// Один вопрос переносится, второй заменяется с переносом, третий
	// удаляется. Освободившийся вопрос получает новое размещение.
	moved, replaced, added := first, second, second
	moved.SortOrder = 2
	replaced.QuestionID, replaced.SortOrder = answerID3, 1
	added.ID, added.SortOrder = "70000000-0000-4000-8000-000000000001", 3
	next := saved[0]
	next.ID = "70000000-0000-4000-8000-000000000002"
	next.Items = []testItem{moved, replaced, added}
	c, err := diffTestStructure(saved, []testSection{next})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.insertSections) != 1 || c.insertSections[0].ID != next.ID || len(c.updateSections) != 0 ||
		!slices.Equal(c.deleteSections, []string{saved[0].ID}) || !slices.Equal(c.newIDs, []string{next.ID, added.ID}) {
		t.Fatalf("изменения разделов и новые UUID: %+v", c)
	}
	if len(c.updateItems) != 1 || c.updateItems[0].SectionID != next.ID || !reflect.DeepEqual(c.updateItems[0].testItem, moved) ||
		len(c.insertItems) != 2 || !reflect.DeepEqual(c.insertItems[0].testItem, replaced) ||
		c.insertItems[0].SectionID != next.ID || !reflect.DeepEqual(c.insertItems[1].testItem, added) ||
		len(c.deleteItems) != 2 || !slices.Contains(c.deleteItems, second.ID) || !slices.Contains(c.deleteItems, removed.ID) {
		t.Fatalf("изменения размещений: %+v", c)
	}
	want := []string{first.QuestionID, second.QuestionID, removed.QuestionID, replaced.QuestionID}
	slices.Sort(want)
	slices.Sort(c.questionIDs)
	if !slices.Equal(c.questionIDs, want) {
		t.Fatalf("для блокировки нужны исходные и итоговые вопросы: %v, получено %v", want, c.questionIDs)
	}
}

func TestStructureDiffEdits(t *testing.T) {
	for _, tc := range []struct {
		name    string
		section bool
		edit    func(*testSection)
	}{
		{"порядок раздела", true, func(s *testSection) { s.SortOrder++ }},
		{"порог", true, func(s *testSection) { *s.PassingPercent = "65.24" }},
		{"сброс порога", true, func(s *testSection) { s.PassingPercent = nil }},
		{"явный запрет", true, func(s *testSection) { s.Data.Navigation.AllowBack = new(bool) }},
		{"порядок вопроса", false, func(s *testSection) { s.Items[0].SortOrder = 3 }},
		{"баллы", false, func(s *testSection) { s.Items[0].Points = nil }},
		{"изменение баллов", false, func(s *testSection) { *s.Items[0].Points = "1.2501" }},
		{"обязательность", false, func(s *testSection) { s.Items[0].IsRequired = false }},
		{"данные", false, func(s *testSection) { delete(s.Items[0].Data, "extra") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := checkBuilderInput(t, []byte(builderInputJSON), "").Sections
			next := checkBuilderInput(t, []byte(builderInputJSON), "").Sections
			tc.edit(&next[0])
			c, err := diffTestStructure(saved, next)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.updateSections)+len(c.updateItems) != 1 || (len(c.updateSections) == 1) != tc.section ||
				len(c.insertSections)+len(c.insertItems)+len(c.deleteSections)+len(c.deleteItems) != 0 {
				t.Fatalf("ожидалось одно обновление: %+v", c)
			}
		})
	}
}

func TestStructureDiffDuplicateQuestion(t *testing.T) {
	s := checkBuilderInput(t, []byte(builderInputJSON), "").Sections[0]
	other := s
	other.ID, other.SortOrder = answerID1, 2
	other.Items = slices.Clone(s.Items[:1])
	other.Items[0].ID = answerID2
	changes, err := diffTestStructure([]testSection{s}, []testSection{s, other})
	var problem *testError
	if changes != nil || !errors.As(err, &problem) {
		t.Fatalf("разрешён повтор вопроса в другом разделе: %+v, %v", changes, err)
	}
	checkTestProblem(t, problem, "test_validation_failed", "sections[1].items[0].question_id")
}
