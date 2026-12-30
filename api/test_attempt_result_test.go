package main

import (
	"math"
	"testing"
)

func TestCreditedResult(t *testing.T) {
	yes, no := true, false
	score := func(points, maximum int64, passed *bool) testScore {
		s := calculateTestScore(points, maximum, nil, nil, testGradingScale{})
		s.passed = passed
		return s
	}
	const maxPoints = math.MaxInt64
	for _, tc := range []struct {
		name, policy string
		first, next  testScore
		takeNext     bool
	}{
		{"успех важнее процента", "best", score(9, 10, &no), score(7, 10, &yes), true},
		{"потеря успеха", "best", score(7, 10, &yes), score(9, 10, &no), false},
		{"обе не пройдены", "best", score(0, 10, &no), score(1, 10, &no), true},
		{"обе пройдены", "best", score(9, 12, &yes), score(8, 10, &yes), true},
		{"равные доли", "best", score(1, 3, &yes), score(3, 9, &yes), false},
		{"оба нуля", "best", score(0, 10, nil), score(0, 12, nil), false},
		{"диагностический", "best", score(8, 10, nil), score(9, 12, nil), false},
		{"оба 75.00%", "best", score(74999, 100000, nil), score(3, 4, nil), true},
		{"разные максимумы и одинаковые 75.00%", "best", score(3, 4, &yes), score(75001, 100000, &yes), true},
		{"одинаковые 75.00% при ухудшении", "best", score(75001, 100000, &yes), score(3, 4, &yes), false},
		{"разные старшие разряды", "best", score(maxPoints/2, maxPoints, nil), score(maxPoints, maxPoints, nil), true},
		{"разница в единицу", "best", score(maxPoints-2, maxPoints-1, nil), score(maxPoints-1, maxPoints, nil), true},
		{"равенство больших долей", "best", score(maxPoints, maxPoints, nil), score(maxPoints-1, maxPoints-1, nil), false},
		{"последняя хуже", "last", score(7, 10, &yes), score(0, 10, &no), true},
		{"последняя равна", "last", score(1, 2, nil), score(2, 4, nil), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := testAttempts{ResultPolicy: tc.policy}
			first := &testAttemptResult{number: 1, testResult: testResult{testScore: tc.first}}
			next := &testAttemptResult{number: 2, testResult: testResult{testScore: tc.next}}
			if settings.creditedResult(nil, nil) != nil || settings.creditedResult(nil, first) != first ||
				settings.creditedResult(first, nil) != first {
				t.Fatal("до завершения второй попытки засчитывается только первая завершённая")
			}
			want := first
			if tc.takeNext {
				want = next
			}
			if got := settings.creditedResult(first, next); got != want {
				t.Fatalf("ожидалась попытка %d, получено %+v", want.number, got)
			}
		})
	}
}

func TestCreditedResultWholeAttempt(t *testing.T) {
	s := variantSnapshotV3(t, true)
	s.Test.Data.GradingScale.Boundaries[1].Percent = "80"
	one, two := s.Sections[0].Items, s.Sections[1].Items
	one[0].EffectivePoints, one[1].EffectivePoints, one[2].EffectivePoints = "2", "6", "8"
	two[0].EffectivePoints, two[1].EffectivePoints, two[2].EffectivePoints = "1", "0.5", "0.5"
	v, problem := buildTestVariant(s, keepVariantOrder)
	if problem != nil {
		t.Fatal(problem)
	}
	first := &testAttemptResult{number: 1, testResult: calculateTestResult(v, testAnswers{
		one[0].ID: {score: 20000}, one[1].ID: {score: 60000},
	})}
	next := &testAttemptResult{number: 2, testResult: calculateTestResult(resultVariant(t, s), testAnswers{
		one[2].ID: {score: 80000}, two[0].ID: {score: 10000},
	})}

	// 8/10 лучше 9/12, хотя во второй попытке больше баллов за второй раздел.
	best := s.Test.Data.attemptSettings().creditedResult(first, next)
	if best.number != 1 || best.score != 80000 || best.maxScore != 100000 || best.percent != 8000 ||
		best.grade != "Зачёт" || !*best.passed || best.sections[0].maxScore != 80000 || best.sections[1].score != 0 {
		t.Fatalf("показатели лучшей попытки: %+v", best)
	}
	last := testAttempts{ResultPolicy: "last"}.creditedResult(first, next)
	if last.number != 2 || last.score != 90000 || last.maxScore != 120000 || last.percent != 7500 ||
		last.grade != "Повторить" || !*last.passed || last.sections[0].maxScore != 100000 || last.sections[1].score != 10000 {
		t.Fatalf("показатели последней попытки: %+v", last)
	}
}
