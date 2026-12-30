package main

import (
	"bytes"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

func variantSnapshot(t *testing.T) *testSnapshot {
	t.Helper()
	snapshot, problem := parseTestSnapshot(snapshotJSON(t))
	if problem != nil {
		t.Fatal(problem)
	}
	return snapshot
}

// Первые два вопроса версии 1, текст и число версии 2. Для выбора
// разрешены две попытки вместо одной, для числа — одна вместо трёх.
func variantSnapshotV3(t *testing.T, reselect bool) *testSnapshot {
	t.Helper()
	card, questions := snapshotFixtureV2(t, false)
	card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
	card.Data.Attempts = &testAttempts{Limit: 3, ResultPolicy: "best", ReselectQuestions: reselect}
	first := &card.Sections[0]
	first.Data.SchemaVersion, first.Data.PassingMode = 2, "percent"
	first.Data.Navigation = testNavigationOverrides{}
	two, one := 2, 1
	first.Items[0].MaxAnswerAttempts = &two
	card.Sections[1].Items[0].MaxAnswerAttempts = &one
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	s, problem := parseTestSnapshot(raw)
	if problem != nil {
		t.Fatal(problem)
	}
	return s
}

// Сдвиг на один элемент позволяет проверить выборку и порядок независимо.
func rotateVariant(n int, swap func(i, j int)) {
	for i := 1; i < n; i++ {
		swap(i-1, i)
	}
}

func keepVariantOrder(int, func(int, int)) {}

func TestVariantRepeatSelection(t *testing.T) {
	for _, tc := range []struct {
		order    string
		reselect bool
		want     []int
	}{
		{"sequential", false, []int{10, 20}},
		{"random", false, []int{20, 10}},
		{"sequential", true, []int{10, 30}},
		{"random", true, []int{30, 10}},
	} {
		s := variantSnapshotV3(t, tc.reselect)
		s.Sections[0].OrderMode = tc.order
		third := &s.Sections[0].Items[2]
		third.EffectivePoints, third.Question.DefaultPoints = "10.8765", "10.8765"
		slices.Reverse(s.Sections)
		before := builderJSON(t, s)

		first, problem := buildTestVariant(s, keepVariantOrder)
		if problem != nil {
			t.Fatal(problem)
		}
		// Фиксация состава не должна отменять случайную выборку
		// при первом запуске другого назначения по тому же снимку.
		independent := resultVariant(t, s)
		if independent.maxPoints != first.maxPoints+10000 {
			t.Fatal("независимый запуск не выбрал третий вопрос")
		}
		selection := first.variantSelection
		second, problem := selection.buildVariant(rotateVariant)
		if problem != nil {
			t.Fatal(problem)
		}
		wantPoints := first.maxPoints
		if tc.reselect {
			wantPoints += 10000
		}
		var orders []int
		for _, item := range second.sections[0].items {
			orders = append(orders, item.source.SortOrder)
		}
		if !slices.Equal(orders, tc.want) || second.maxPoints != wantPoints {
			t.Errorf("%s, повторная выборка %t: получено %v и %d, ожидалось %v и %d",
				tc.order, tc.reselect, orders, second.maxPoints, tc.want, wantPoints)
		}
		// Повторная выборка может дать тот же состав. Перемешивание
		// второй попытки не должно менять основу для третьей.
		thirdVariant, problem := selection.buildVariant(keepVariantOrder)
		if problem != nil || !reflect.DeepEqual(first, thirdVariant) ||
			first.sections[0].items[0].source.SortOrder != 10 || first.sections[0].items[1].source.SortOrder != 20 ||
			!bytes.Equal(before, builderJSON(t, s)) {
			t.Fatalf("потерян исходный состав или изменён снимок: %v", problem)
		}
	}
}

func TestVariantSelectionAndOrder(t *testing.T) {
	snapshot := variantSnapshot(t)
	items := append(slices.Clone(snapshot.Sections[0].Items), snapshot.Sections[1].Items[:2]...)
	for i := range items {
		items[i].IsRequired = i == 1 || i == 4
	}
	for _, tc := range []struct {
		mode, order string
		count       int
		want        []int
	}{
		{"all", "sequential", 0, []int{10, 20, 30, 40, 50}},
		{"all", "random", 0, []int{20, 30, 40, 50, 10}},
		{"random", "sequential", 2, []int{20, 50}},
		{"random", "sequential", 3, []int{20, 30, 50}},
		{"random", "sequential", 4, []int{20, 30, 40, 50}},
		{"random", "sequential", 5, []int{10, 20, 30, 40, 50}},
		{"random", "random", 2, []int{50, 20}},
		{"random", "random", 3, []int{50, 30, 20}},
	} {
		section := snapshotSection{SelectionMode: tc.mode, OrderMode: tc.order, Items: items}
		if tc.mode == "random" {
			section.SelectionCount = &tc.count
		}
		got := selectVariantItems(&section, rotateVariant)
		orderVariantItems(&section, got, rotateVariant)
		var orders []int
		for _, item := range got {
			orders = append(orders, item.SortOrder)
			if item != &items[item.SortOrder/10-1] {
				t.Fatal("потеряна связь размещения с исходным вопросом")
			}
		}
		if !slices.Equal(orders, tc.want) {
			t.Errorf("%s/%s, размер %d: получили %v, ожидали %v", tc.mode, tc.order, tc.count, orders, tc.want)
		}
	}
}

func TestVariantSampleWithoutReplacement(t *testing.T) {
	section := variantSnapshot(t).Sections[0]
	section.OrderMode = "random"
	rng := rand.New(rand.NewPCG(13, 6))
	for required := 0; required <= len(section.Items); required++ {
		for i := range section.Items {
			section.Items[i].IsRequired = i < required
		}
		for count := max(1, required); count <= len(section.Items); count++ {
			section.SelectionCount = &count
			got := selectVariantItems(&section, rng.Shuffle)
			seen := make(map[string]bool)
			for _, item := range got {
				seen[item.QuestionID] = true
			}
			if len(got) != count || len(seen) != count {
				t.Fatalf("ожидали %d разных вопросов, получили %d из %d", count, len(seen), len(got))
			}
			for _, item := range section.Items[:required] {
				if !seen[item.QuestionID] {
					t.Fatalf("в выборке нет обязательного вопроса %s", item.QuestionID)
				}
			}
		}
	}
}

func TestVariantNavigationAndPoints(t *testing.T) {
	s := variantSnapshot(t)
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: false}
	first, second := &s.Sections[0], &s.Sections[1]
	first.OrderMode = "sequential"
	allow, deny := true, false
	first.Data.Navigation = testNavigationOverrides{AllowBack: &deny, AllowSkip: &allow}
	second.Data.Navigation = testNavigationOverrides{Mode: ptr("sequential")}
	// После сдвига в первый раздел входят обязательный вопрос с заданной
	// стоимостью и третий вопрос с минимальной наследуемой стоимостью.
	third := &first.Items[2]
	third.EffectivePoints, third.Question.DefaultPoints = "0.0001", "0.0001"
	slices.Reverse(second.Items)
	slices.Reverse(s.Sections)
	before := builderJSON(t, s)
	v, problem := buildTestVariant(s, rotateVariant)
	if problem != nil {
		t.Fatal(problem)
	}
	if len(v.sections) != 2 || v.sections[0].source != &s.Sections[1] || v.sections[1].source != &s.Sections[0] {
		t.Fatal("нарушен порядок разделов")
	}
	a, b := v.sections[0], v.sections[1]
	if !reflect.DeepEqual(a.navigation, testNavigation{Mode: "free", AllowSkip: true, ShowQuestionMap: &allow}) ||
		!reflect.DeepEqual(b.navigation, testNavigation{Mode: "sequential", AllowBack: true, ShowQuestionMap: &deny}) {
		t.Fatalf("ошибка наследования навигации: %+v, %+v", a.navigation, b.navigation)
	}
	if len(a.items) != 2 || !a.items[0].source.IsRequired || a.items[1].source != third ||
		a.items[0].maxPoints != 999_999_999_999 || a.items[1].maxPoints != 1 || a.maxPoints != 1_000_000_000_000 {
		t.Fatalf("ошибка выборки или расчёта баллов первого раздела: %+v", a)
	}
	if len(b.items) != 3 || b.items[0].source.SortOrder != 40 || b.items[2].source.SortOrder != 60 ||
		b.maxPoints != 3*98_765 || v.maxPoints != a.maxPoints+b.maxPoints {
		t.Fatalf("второй раздел: %+v, всего %d", b, v.maxPoints)
	}
	if !bytes.Equal(before, builderJSON(t, s)) {
		t.Fatal("формирование варианта изменило снимок")
	}
	parent := testNavigation{Mode: "sequential", AllowSkip: true}
	overrides := testNavigationOverrides{Mode: ptr("free"), AllowBack: &allow, AllowSkip: &deny}
	if got := variantNavigation(parent, overrides); !reflect.DeepEqual(got, testNavigation{Mode: "free", AllowBack: true, ShowQuestionMap: &allow}) {
		t.Fatalf("не применены явные настройки раздела: %+v", got)
	}
}

func TestVariantAnswerOrder(t *testing.T) {
	for _, shuffleSingle := range []bool{true, false} {
		s := variantSnapshotV3(t, false)
		first := &s.Sections[0]
		first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
		*first.Items[0].Question.Data.Settings.ShuffleAnswers = shuffleSingle
		*first.Items[1].Question.Data.Settings.ShuffleAnswers = !shuffleSingle
		before := builderJSON(t, s)

		// В каждой попытке меняем порядок только у одной из двух сторон
		// соответствия. Оба правых текста совпадают, UUID у них разные.
		flips := []bool{true, shuffleSingle, !shuffleSingle, true}
		calls := 0
		initial, problem := buildTestVariant(s, keepVariantOrder)
		if problem != nil {
			t.Fatal(problem)
		}
		v, problem := initial.variantSelection.buildVariant(func(n int, swap func(i, j int)) {
			if n != 2 || calls >= len(flips) {
				t.Fatalf("неожиданная перестановка %d размером %d", calls+1, n)
			}
			if flips[calls] {
				swap(0, 1)
			}
			calls++
		})
		if problem != nil || calls != len(flips) {
			t.Fatalf("ожидались перестановки выбора, обеих сторон и ранжирования, получено %d, ошибка %v", calls, problem)
		}
		for i, section := range v.sections {
			if len(section.items) != 3 {
				t.Fatalf("выдано %d вопросов из трёх", len(section.items))
			}
			for j, item := range section.items {
				src := &s.Sections[i].Items[j]
				if item.source != src || item.source.QuestionID != src.Question.ID {
					t.Fatal("изменилась связь с вопросом при перемешивании")
				}
				answers := src.Question.Data.Answers
				var options, left, right []textAnswer
				switch src.Question.Type {
				case questionMultipleChoice, questionMultipleResponse:
					options = []textAnswer{answers[0].(*choiceAnswer).textAnswer, answers[1].(*choiceAnswer).textAnswer}
					if *src.Question.Data.Settings.ShuffleAnswers {
						slices.Reverse(options)
					}
				case questionMatchItem:
					a, b := answers[0].(*matchAnswer), answers[1].(*matchAnswer)
					left, right = []textAnswer{a.Left, b.Left}, []textAnswer{a.Right, b.Right}
					if shuffleSingle {
						slices.Reverse(left)
					} else {
						slices.Reverse(right)
					}
				case questionOrder:
					options = []textAnswer{answers[1].(*orderAnswer).textAnswer, answers[0].(*orderAnswer).textAnswer}
				case questionGapFill, questionNumerical:
					// Для ввода текста и числа списков нет.
				}
				if !slices.Equal(item.options, options) || !slices.Equal(item.left, left) || !slices.Equal(item.right, right) {
					t.Errorf("%s: нарушены порядок, UUID или текст элементов: %+v", src.Question.Type, item)
				}
			}
		}
		original, problem := buildTestVariant(s, keepVariantOrder)
		if problem != nil || !reflect.DeepEqual(initial, original) || !bytes.Equal(before, builderJSON(t, s)) {
			t.Fatal("изменились ответы первой попытки или эталоны снимка")
		}
	}
}

func TestVariantAnswerFormatsV2(t *testing.T) {
	s := variantSnapshot(t)
	s.SchemaVersion, s.GradingEngineVersion = 2, 2
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount = "all", nil
	for _, section := range s.Sections {
		for i := range section.Items {
			q := &section.Items[i].Question
			in := questionInput{questionFields: q.questionFields}
			switch q.Type {
			case questionGapFill:
				in.Data = []byte(gapDocumentV2)
			case questionNumerical:
				in.Data = []byte(numericDocumentV2)
			default:
				q.Data.SchemaVersion = 2
				in.Data = builderJSON(t, q.Data)
			}
			q.Data = checkQuestionValidation(t, in, "", "")
		}
	}
	before := builderJSON(t, s)
	v := resultVariant(t, s)
	var pairs []testAnswerPair
	for _, answer := range s.Sections[1].Items[1].Question.Data.Answers {
		pair := answer.(*matchAnswer)
		pairs = append(pairs, testAnswerPair{pair.Left.ID, pair.Right.ID})
	}
	answers := map[questionType]string{
		questionMultipleChoice:   `{"option_id":"` + answerID1 + `"}`,
		questionMultipleResponse: answerIDs("option_ids", answerID2, answerID1),
		questionGapFill:          `{"text":"Список  Книг\nдля чтения  на лето"}`,
		questionNumerical:        `{"value":-49.999993}`,
		questionMatchItem:        string(builderJSON(t, testAnswer{Pairs: pairs})),
		questionOrder:            answerIDs("ordered_ids", answerID1, answerID2),
	}
	for _, section := range v.sections {
		for i := range section.items {
			item := &section.items[i]
			raw := answers[item.source.Question.Type]
			checkInvalidAnswer(t, item, item.source.QuestionID, raw, "item_id")
			grade := checkTestGrade(t, item, raw, true)
			checkBuilderJSON(t, grade.answer, raw)
			delete(answers, item.source.Question.Type)
		}
	}
	if len(answers) != 0 || !bytes.Equal(before, builderJSON(t, s)) {
		t.Fatal("Потерян вопрос варианта или изменён исходный снимок")
	}
}

func TestVariantReplayAndIsolation(t *testing.T) {
	s := variantSnapshot(t)
	build := func() *testVariant {
		t.Helper()
		v, problem := buildTestVariant(s, rand.New(rand.NewPCG(42, 17)).Shuffle)
		if problem != nil {
			t.Fatal(problem)
		}
		return v
	}
	a, b := build(), build()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("одинаковый источник случайности дал разные варианты")
	}
	slices.Reverse(b.sections[0].items)
	b.sections[1].items[1].right[0].Text = "изменено"
	slices.Reverse(b.sections[1].items[2].options)
	if !reflect.DeepEqual(a, build()) {
		t.Fatal("другое прохождение изменило уже сформированный вариант")
	}
}

func TestVariantRejectsInvalidPoints(t *testing.T) {
	s := variantSnapshot(t)
	required := &s.Sections[0].Items[0]
	for _, points := range []questionPoints{"0", "-1", "0.00001", "100000000"} {
		required.EffectivePoints = points
		v, problem := buildTestVariant(s, rotateVariant)
		if v != nil || problem == nil || problem.QuestionID != required.QuestionID {
			t.Fatalf("неверные баллы %s: вариант %v, ошибка %v", points, v, problem)
		}
	}
}
