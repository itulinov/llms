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
	passed   *bool // nil для диагностического теста или раздела без порога
	grade    string
}

type testResult struct {
	testScore
	sections []testScore
}

// В снимках 1/1 и 2/2 нет блока абсолютного порога.
func (t *snapshotThreshold) passingPoints() *testNumber {
	if t == nil {
		return nil
	}
	return t.PassingPoints
}

func calculateTestResult(v *testVariant, answers testAnswers) testResult {
	test := &v.snapshot.Test
	result := testResult{sections: make([]testScore, len(v.sections))}
	var total int64
	hasSectionThreshold, allPassed := false, true
	for i, section := range v.sections {
		var score int64
		for _, item := range section.items {
			// gradeTestAnswer начисляет не больше стоимости вопроса,
			// а сумма стоимостей проверена в buildTestVariant.
			score += answers[item.source.ID].score
		}
		total += score
		part := calculateTestScore(score, section.maxPoints,
			section.source.PassingPercent, section.source.passingPoints(), testGradingScale{})
		result.sections[i] = part
		if part.passed != nil {
			hasSectionThreshold = true
			allPassed = allPassed && *part.passed
		}
	}
	result.testScore = calculateTestScore(total, v.maxPoints, test.PassingPercent, test.passingPoints(), test.Data.GradingScale)
	if test.Data.RequireAllSections && hasSectionThreshold {
		passed := allPassed && (result.passed == nil || *result.passed)
		result.passed = &passed
	}
	return result
}

// У проверенного варианта 0 <= score <= maxScore и maxScore > 0.
// Произведение может занимать больше 64 бит, частное всегда в 0..10000.
func calculateTestScore(score, maxScore int64, passingPercent, passingPoints *testNumber, scale testGradingScale) testScore {
	hi, lo := bits.Mul64(uint64(score), 10000)
	units, remainder := bits.Div64(hi, lo, uint64(maxScore))
	result := testScore{score: score, maxScore: maxScore, percent: int64(units)}

	// В проверенном снимке задан максимум один порог. Для процентного
	// порога и шкалы достаточно целой части частного без округления.
	switch {
	case passingPercent != nil:
		threshold, _ := testPercent(*passingPercent)
		passed := result.percent >= threshold
		result.passed = &passed
	case passingPoints != nil:
		threshold, _ := testPassingPoints(*passingPoints)
		passed := score >= threshold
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
