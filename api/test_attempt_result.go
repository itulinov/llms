package main

import "math/bits"

// Номер и все показатели принадлежат одной завершённой попытке.
// У незавершённой попытки результата ещё нет (nil).
type testAttemptResult struct {
	number int
	testResult
}

// Передаём попытки по мере завершения. При равенстве сохраняем
// ранее засчитанную попытку, хранить всю историю для выбора не нужно.
func (a testAttempts) creditedResult(credited, latest *testAttemptResult) *testAttemptResult {
	if latest == nil {
		return credited
	}
	if credited == nil || a.ResultPolicy == "last" || latest.betterThan(credited) {
		return latest
	}
	return credited
}

func (r *testAttemptResult) betterThan(other *testAttemptResult) bool {
	if r.passed != nil && other.passed != nil && *r.passed != *other.passed {
		return *r.passed
	}
	// Максимумы вариантов могут различаться. Сравниваем точные доли
	// по обеим половинам 128-битных перекрёстных произведений.
	hi, lo := bits.Mul64(uint64(r.score), uint64(other.maxScore))
	otherHi, otherLo := bits.Mul64(uint64(other.score), uint64(r.maxScore))
	return hi > otherHi || hi == otherHi && lo > otherLo
}
