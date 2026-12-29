package main

import "math/bits"

// По UUID размещения хранится только последняя принятая оценка.
// При повторных попытках в сумму входит одна стоимость размещения.
// Отсутствие записи равносильно пропуску.
type testAnswers map[string]gradedAnswer

// Внутренний результат не зависит от настроек его показа. Баллы выражены
// в десятитысячных долях, процент для отображения — в сотых.
type testScore struct {
	score    int64
	maxScore int64
	percent  int64
	passed   *bool // nil для раздела без проходного балла
	grade    string
}

type testResult struct {
	testScore
	sections []testScore
}

func calculateTestResult(v *testVariant, answers testAnswers) testResult {
	test := &v.snapshot.Test
	result := testResult{sections: make([]testScore, len(v.sections))}
	var total int64
	allPassed := true
	for i, section := range v.sections {
		var score int64
		for _, item := range section.items {
			// gradeTestAnswer начисляет не больше стоимости вопроса,
			// а сумма стоимостей проверена в buildTestVariant.
			score += answers[item.source.ID].score
		}
		total += score
		part := calculateTestScore(score, section.maxPoints, section.source.PassingPercent, testGradingScale{})
		result.sections[i] = part
		if part.passed != nil && !*part.passed {
			allPassed = false
		}
	}
	result.testScore = calculateTestScore(total, v.maxPoints, test.PassingPercent, test.Data.GradingScale)
	if test.Data.RequireAllSections && !allPassed {
		*result.passed = false
	}
	return result
}

// У проверенного варианта 0 <= score <= maxScore и maxScore > 0.
// Произведение может занимать больше 64 бит, частное всегда в 0..10000.
func calculateTestScore(score, maxScore int64, passing *testNumber, scale testGradingScale) testScore {
	hi, lo := bits.Mul64(uint64(score), 10000)
	units, remainder := bits.Div64(hi, lo, uint64(maxScore))
	result := testScore{score: score, maxScore: maxScore, percent: int64(units)}

	// Все пороги снимка — целые числа сотых. Для сравнения с ними
	// достаточно целой части частного без округления.
	if passing != nil {
		threshold, _ := testPercent(*passing)
		passed := result.percent >= threshold
		result.passed = &passed
	}
	if scale.Enabled {
		for _, boundary := range scale.Boundaries {
			threshold, _ := testPercent(boundary.Percent)
			if result.percent < threshold {
				break
			}
			result.grade = boundary.Grade
		}
	}
	// half_up только для показа. Остаток меньше положительного int64.
	if remainder*2 >= uint64(maxScore) {
		result.percent++
	}
	return result
}
