package main

import (
	"math"
	"math/bits"
	"testing"
)

func thresholdItem(points questionPoints, required bool) testItem {
	return testItem{
		IsRequired:       required,
		TestQuestionInfo: &TestQuestionInfo{QuestionStatus: questionActive, DefaultPoints: points},
	}
}

func TestBuilderPointRanges(t *testing.T) {
	count, override := 2, testNumber("3")
	in := testInput{Sections: []testSection{
		{SelectionMode: "random", SelectionCount: &count, Items: []testItem{
			thresholdItem("9", false), thresholdItem("1", true), thresholdItem("5", false), thresholdItem("7", false),
		}},
		{SelectionMode: "all", Items: []testItem{thresholdItem("0.0001", false), thresholdItem("99999999.9999", true)}},
	}}
	in.Sections[0].Items[1].Points = &override
	total, sections, warnings := in.pointRanges(cardQuestionPoints)
	if len(warnings) != 0 || sections[0] != (testPointRange{80000, 120000}) ||
		sections[1] != (testPointRange{1_000_000_000_000, 1_000_000_000_000}) ||
		total != (testPointRange{1_000_000_080_000, 1_000_000_120_000}) {
		t.Fatalf("диапазоны разделов %v, теста %v, предупреждения %v", sections, total, warnings)
	}
	// Сортировка стоимости не меняет порядок размещений.
	if in.Sections[0].Items[0].DefaultPoints != "9" {
		t.Fatal("изменился порядок вопросов")
	}
}

// Для каждого состава обязательных вопросов перебираем все подмножества
// заданного размера. Эталон не использует сортировку и расчёт через крайние цены.
func TestBuilderPointRangesExhaustive(t *testing.T) {
	prices := []int64{80000, 1, 30000, 80000, 49999, 999_999_999_999}
	for n := 1; n <= len(prices); n++ {
		items := make([]testItem, n)
		for i, units := range prices[:n] {
			items[i] = thresholdItem(questionPoints(pointsForPlayer(units)), false)
		}
		for required := 0; required < 1<<n; required++ {
			for i := range items {
				items[i].IsRequired = required&(1<<i) != 0
			}
			for count := 1; count <= n; count++ {
				want := testPointRange{minimum: math.MaxInt64}
				for mask := 1; mask < 1<<n; mask++ {
					if mask&required != required || bits.OnesCount(uint(mask)) != count {
						continue
					}
					var sum int64
					for i, units := range prices[:n] {
						if mask&(1<<i) != 0 {
							sum += units
						}
					}
					want.minimum, want.maximum = min(want.minimum, sum), max(want.maximum, sum)
				}
				s := testSection{SelectionMode: "random", SelectionCount: &count, Items: items}
				got, warnings := s.pointRange("sections[0]", cardQuestionPoints)
				if want.maximum == 0 {
					if len(warnings) != 1 || warnings[0].Field != "sections[0].selection_count" {
						t.Fatalf("принята невозможная выборка %d/%d, обязательные %b", count, n, required)
					}
				} else if len(warnings) != 0 || got != want {
					t.Fatalf("выборка %d/%d, обязательные %b: получено %v, ожидалось %v, ошибки %v",
						count, n, required, got, want, warnings)
				}
			}
		}
	}
}

func TestBuilderPointRangeOverflow(t *testing.T) {
	total := testPointRange{math.MaxInt64 - 5, math.MaxInt64 - 2}
	if !total.add(1, 2) || total.maximum != math.MaxInt64 {
		t.Fatal("отклонена допустимая сумма")
	}
	before := total
	if total.add(1, 1) || total != before {
		t.Fatal("переполнение максимума изменило сумму")
	}
}

func TestBuilderInvalidPointRanges(t *testing.T) {
	for _, tc := range []struct {
		field  string
		change func(*testSection)
	}{
		{"items", func(s *testSection) { s.Items = nil }},
		{"selection_mode", func(s *testSection) { s.SelectionMode = "unknown" }},
		{"selection_count", func(s *testSection) { s.SelectionCount = nil }},
		{"selection_count", func(s *testSection) { *s.SelectionCount = 0 }},
		{"selection_count", func(s *testSection) { *s.SelectionCount = 3 }},
		{"selection_count", func(s *testSection) { s.Items[1].IsRequired = true }},
		{"items[1].question_id", func(s *testSection) { s.Items[1].TestQuestionInfo = nil }},
		{"items[1].question_id", func(s *testSection) { s.Items[1].QuestionStatus = questionArchive }},
		{"items[1].question.default_points", func(s *testSection) { s.Items[1].DefaultPoints = "0.00001" }},
		{"items[0].points", func(s *testSection) { v := testNumber("0"); s.Items[0].Points = &v }},
	} {
		count, threshold := 1, testNumber("100")
		card := testCard{}
		card.Data.SchemaVersion, card.Data.PassingMode, card.PassingPoints = 2, "points", &threshold
		card.Sections = []testSection{{
			SelectionMode: "random", SelectionCount: &count, PassingPoints: &threshold,
			Data:  testSectionData{SchemaVersion: 2, PassingMode: "points"},
			Items: []testItem{thresholdItem("3", true), thresholdItem("2", false)},
		}}
		tc.change(&card.Sections[0])
		warnings := card.publicationWarnings()
		if len(warnings) != 1 || warnings[0].Field != "sections[0]."+tc.field {
			t.Errorf("ожидалась только ошибка состава %s, получено %v", tc.field, warnings)
		}
	}
}
