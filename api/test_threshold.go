package main

import (
	"fmt"
	"math"
	"slices"
)

// Границы суммы варианта в десятитысячных долях балла. У корректного
// непустого состава обе границы положительны. Нулевая пара означает,
// что состав не позволяет определить диапазон.
type testPointRange struct {
	minimum int64
	maximum int64
}

func (r *testPointRange) add(low, high int64) bool {
	if low > math.MaxInt64-r.minimum || high > math.MaxInt64-r.maximum {
		return false
	}
	r.minimum += low
	r.maximum += high
	return true
}

// Карточка и снимок получают стоимость и доступность вопроса из разных
// источников. Индивидуальные баллы размещения применяем одинаково.
type testQuestionLookup func(*testItem) (questionPoints, bool)

func cardQuestionPoints(item *testItem) (questionPoints, bool) {
	if item.TestQuestionInfo == nil {
		return "", false
	}
	return item.DefaultPoints, item.QuestionStatus == questionActive
}

func (item *testItem) pointUnits(path string, index int, lookup testQuestionLookup) (int64, *testWarning) {
	value, available := lookup(item)
	if !available {
		field := fmt.Sprintf("%s.items[%d].question_id", path, index)
		return 0, &testWarning{field, "Вопрос неактивен или недоступен"}
	}
	field := "question.default_points"
	if item.Points != nil {
		value, field = questionPoints(*item.Points), "points"
	}
	units, ok := scaledQuestionNumber([]byte(value), 12, 4)
	if !ok || units <= 0 {
		field = fmt.Sprintf("%s.items[%d].%s", path, index, field)
		return 0, &testWarning{field, "Некорректное количество баллов за вопрос"}
	}
	return units, nil
}

func (s *testSection) pointRange(path string, lookup testQuestionLookup) (testPointRange, []testWarning) {
	if problem := validateTestSelection(s, path); problem != nil {
		return testPointRange{}, []testWarning{{problem.Field, problem.Message}}
	}
	if len(s.Items) == 0 {
		return testPointRange{}, []testWarning{{path + ".items", "В разделе нет вопросов"}}
	}
	selected := s.selectedCount()
	var required int
	for i := range s.Items {
		if s.Items[i].IsRequired {
			required++
		}
	}
	var warnings []testWarning
	if selected > len(s.Items) {
		warnings = append(warnings, testWarning{path + ".selection_count", "Размер выборки превышает число вопросов"})
	} else if required > selected {
		warnings = append(warnings, testWarning{path + ".selection_count", "Обязательных вопросов больше размера выборки"})
	}

	var result testPointRange
	var optional []int64
	overflow := testWarning{path + ".items", "Сумма баллов раздела слишком велика"}
	for i := range s.Items {
		item := &s.Items[i]
		units, problem := item.pointUnits(path, i, lookup)
		if problem != nil {
			warnings = append(warnings, *problem)
			continue
		}
		if !item.IsRequired && selected < len(s.Items) {
			optional = append(optional, units)
		} else if !result.add(units, units) {
			return testPointRange{}, []testWarning{overflow}
		}
	}
	if len(warnings) > 0 {
		return testPointRange{}, warnings
	}
	// Обязательные уже вошли в обе суммы. Оставшиеся места заполняем
	// с противоположных концов отсортированного списка стоимостей.
	if selected < len(s.Items) && selected > required {
		slices.Sort(optional)
		for i := 0; i < selected-required; i++ {
			if !result.add(optional[i], optional[len(optional)-1-i]) {
				return testPointRange{}, []testWarning{overflow}
			}
		}
	}
	return result, nil
}

func (in *testInput) pointRanges(lookup testQuestionLookup) (testPointRange, []testPointRange, []testWarning) {
	if len(in.Sections) == 0 {
		return testPointRange{}, nil, []testWarning{{"sections", "Нет разделов"}}
	}
	var total testPointRange
	var warnings []testWarning
	sections := make([]testPointRange, len(in.Sections))
	for i := range in.Sections {
		part, issues := in.Sections[i].pointRange(fmt.Sprintf("sections[%d]", i), lookup)
		sections[i] = part
		warnings = append(warnings, issues...)
		if len(warnings) == 0 && !total.add(part.minimum, part.maximum) {
			warnings = append(warnings, testWarning{"sections", "Сумма баллов теста слишком велика"})
		}
	}
	if len(warnings) != 0 {
		// Нельзя сравнивать проходной балл с суммой только части разделов.
		total = testPointRange{}
	}
	return total, sections, warnings
}
