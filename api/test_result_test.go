package main

import (
	"math"
	"testing"
)

func TestResultPercentAndGrade(t *testing.T) {
	scale := testGradingScale{Enabled: true, Boundaries: []testGradeBoundary{
		{Percent: "0", Grade: "Начало"},
		{Percent: "74.99", Grade: "Почти"},
		{Percent: "75", Grade: "Зачёт"},
		{Percent: "100", Grade: "Отлично"},
	}}
	for _, tc := range []struct {
		score, maxScore int64
		threshold       testNumber
		passed          bool
		percent         int64
		grade           string
	}{
		{0, 1, "0", true, 0, "Начало"},
		{0, 1, "0.01", false, 0, "Начало"},
		{1, 20000, "0.01", false, 1, "Начало"},
		{74989, 100000, "74.99", false, 7499, "Начало"},
		{74990, 100000, "74.99", true, 7499, "Почти"},
		{74994, 100000, "75", false, 7499, "Почти"},
		{74995, 100000, "75", false, 7500, "Почти"},
		{74999, 100000, "75", false, 7500, "Почти"},
		{75000, 100000, "75", true, 7500, "Зачёт"},
		{75001, 100000, "80", false, 7500, "Зачёт"},
		{2, 3, "66.67", false, 6667, "Начало"},
		{1, 1, "100", true, 10000, "Отлично"},
	} {
		got := calculateTestScore(tc.score, tc.maxScore, &tc.threshold, scale)
		if got.passed == nil || *got.passed != tc.passed || got.percent != tc.percent || got.grade != tc.grade {
			t.Errorf("%d/%d при пороге %s: получено %+v, ожидалось %+v", tc.score, tc.maxScore, tc.threshold, got, tc)
		}
	}
	scale.Enabled = false
	got := calculateTestScore(1, 1, nil, scale)
	if got.passed != nil || got.grade != "" || got.percent != 10000 {
		t.Errorf("раздел без порога, шкала отключена: %+v", got)
	}
}

func TestResultLargeProducts(t *testing.T) {
	// Максимум кратен четырём. Отличие в одну десятитысячную балла
	// должно влиять на оценку и при переполнении 64-битного произведения.
	const maximum = math.MaxInt64 - 3
	const boundary = maximum / 4 * 3
	threshold := testNumber("75.00")
	scale := testGradingScale{Enabled: true, Boundaries: []testGradeBoundary{
		{Percent: "0", Grade: "Нет"}, {Percent: threshold, Grade: "Да"},
	}}
	for _, delta := range []int64{-1, 0, 1} {
		got := calculateTestScore(boundary+delta, maximum, &threshold, scale)
		want := delta >= 0
		if got.percent != 7500 || *got.passed != want || (got.grade == "Да") != want {
			t.Fatalf("смещение %d: %+v", delta, got)
		}
	}
	threshold = "100"
	got := calculateTestScore(math.MaxInt64-1, math.MaxInt64, &threshold, testGradingScale{})
	if got.percent != 10000 || *got.passed {
		t.Fatalf("округление у верхней границы: %+v", got)
	}
}

func resultVariant(t *testing.T, s *testSnapshot) *testVariant {
	t.Helper()
	v, problem := buildTestVariant(s, rotateVariant)
	if problem != nil {
		t.Fatal(problem)
	}
	return v
}

func TestResultConditionPoints(t *testing.T) {
	s := variantSnapshot(t)
	s.SchemaVersion, s.GradingEngineVersion = 2, 2
	first, second := &s.Sections[0], &s.Sections[1]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	text, number := &first.Items[2], &second.Items[0]
	in := validationInputV2(questionGapFill, `{"id":"`+answerID1+`","operator":"eq","text":"Книга"},
		{"id":"`+answerID2+`","operator":"contains","text":"книг"}`, "")
	text.Question.Data = checkQuestionValidation(t, in, "", "")
	points := testNumber("3.1234")
	text.Points = &points
	text.EffectivePoints, text.PointsSource = snapshotPoints(text.Points, text.Question)
	number.Question.Data = checkQuestionValidation(t, questionWithData(questionNumerical, numericDocumentV2), "", "")
	v := resultVariant(t, s)
	a, b := v.sections[0].items, v.sections[1].items

	// Два совпадения дают стоимость размещения один раз. Для числа
	// действует стоимость из банка, если подошло хотя бы одно условие.
	answers := testAnswers{
		a[1].source.ID: *checkTestGrade(t, &a[1], answerIDs("option_ids", answerID1, answerID2), true),
		text.ID:        *checkTestGrade(t, &a[2], `{"text":" КНИГА "}`, true),
		number.ID:      *checkTestGrade(t, &b[0], `{"value":-24.560001}`, true),
	}
	const inherited, overridden = 98_765, 31_234
	result := calculateTestResult(v, answers)
	if result.sections[0].score != inherited+overridden || result.sections[1].score != inherited || result.score != 2*inherited+overridden {
		t.Fatalf("Ошибка начисления баллов за вопросы обеих версий: %+v", result)
	}
	answers[number.ID] = *checkTestGrade(t, &b[0], `{"value":-24.560002}`, false)
	if got := calculateTestResult(v, answers); got.score != inherited+overridden || got.sections[1].score != 0 {
		t.Fatalf("За ответ вне обоих условий начислены баллы: %+v", got)
	}
}

func TestResultAttemptPoints(t *testing.T) {
	v := resultVariant(t, newAttemptFixture(t, 3).snapshot)
	p := previewSession{variant: v, answers: make(testAnswers)}
	choice, number := &v.sections[0].items[0], &v.sections[1].items[0]
	// Проверяем результат в том числе между попытками, когда тест
	// может завершиться по времени или по инициативе пользователя.
	for _, step := range []struct {
		item          *variantItem
		answer        string
		first, second int64
	}{
		{choice, wrongChoice, 0, 0},
		{number, `{"value":-24.560002}`, 0, 0},
		{choice, rightChoice, 999_999_999_999, 0},
		{number, `{"value":-51}`, 999_999_999_999, 0},
		{number, `{"value":-50}`, 999_999_999_999, 98_765},
	} {
		in := previewRequest{action: "attempt", itemID: step.item.source.ID, answer: []byte(step.answer)}
		if problem := p.attempt(step.item, in); problem != nil {
			t.Fatal(problem)
		}
		got := calculateTestResult(v, p.answers)
		if got.score != step.first+step.second || got.sections[0].score != step.first || got.sections[1].score != step.second {
			t.Fatalf("неверная сумма по последним попыткам: %+v", got)
		}
	}
}

func TestResultIssuedQuestions(t *testing.T) {
	s := variantSnapshot(t)
	first, second := &s.Sections[0], &s.Sections[1]
	first.OrderMode = "sequential"
	first.Items[0].EffectivePoints = "7.4999"
	first.Items[1].EffectivePoints = "99999999.9999" // вне выборки
	first.Items[2].EffectivePoints = "2.5001"
	second.Items[0].EffectivePoints = "0.0001"
	second.Items[1].EffectivePoints = "9.9998"
	second.Items[2].EffectivePoints = "0.0001"
	s.Test.Data.GradingScale.Boundaries[1].Percent = "37.50"

	for _, tc := range []struct {
		name          string
		requireAll    bool
		test, a, b    testNumber
		passed, first bool
	}{
		{"обязательный раздел ниже порога до округления", true, "37.50", "75", "", false, false},
		{"необязательный раздел", false, "37.50", "75", "", true, false},
		{"второй раздел без порога", true, "37.50", "74.99", "", true, true},
		{"нулевой порог второго раздела", true, "37.50", "74.99", "0", true, true},
		{"второй раздел не пройден", true, "0", "74.99", "0.01", false, true},
		{"тест не пройден при пройденных разделах", true, "37.51", "74.99", "0", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.Test.Data.RequireAllSections = tc.requireAll
			s.Test.PassingPercent, first.PassingPercent, second.PassingPercent = &tc.test, &tc.a, nil
			if tc.b != "" {
				second.PassingPercent = &tc.b
			}
			v := resultVariant(t, s)
			a, b := v.sections[0].items, v.sections[1].items
			answers := testAnswers{
				a[0].source.ID:    *checkTestGrade(t, &a[0], `{"option_id":"`+answerID1+`"}`, true),
				a[1].source.ID:    {},
				b[0].source.ID:    *checkTestGrade(t, &b[0], `{"value":0}`, true),
				b[2].source.ID:    *checkTestGrade(t, &b[2], answerIDs("ordered_ids", answerID2, answerID1), false),
				first.Items[1].ID: {score: 999_999_999_999},
			}
			result := calculateTestResult(v, answers)
			if result.maxScore != 200000 || result.score != 75000 || result.percent != 3750 ||
				*result.passed != tc.passed || result.grade != "Зачёт" || len(result.sections) != 2 {
				t.Fatalf("результат теста: %+v", result)
			}
			one, two := result.sections[0], result.sections[1]
			if one.maxScore != 100000 || one.score != 74999 || one.percent != 7500 || *one.passed != tc.first {
				t.Fatalf("первый раздел: %+v", one)
			}
			if two.maxScore != 100000 || two.score != 1 || two.percent != 0 ||
				(two.passed == nil) != (tc.b == "") || two.passed != nil && *two.passed != (tc.b == "0") {
				t.Fatalf("второй раздел: %+v", two)
			}
		})
	}
}
