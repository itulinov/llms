package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Зачёт и срок конкретного запуска уже зафиксированы. Позднее продление
// назначения и новое правило зачёта в конструкторе на них не влияют.
const resultAttemptColumns = `p.id, p.assignment_id, p.attempt_number, p.id=a.credited_attempt_id AS is_credited,
	p.started_at, p.finished_at, p.effective_due_at, p.issued_count, p.data ? 'legacy' AS legacy,
	p.score, p.max_score, p.score_percent, p.is_passed, p.grade, p.finish_reason,
	extract(epoch FROM p.finished_at - p.started_at) AS duration_seconds`

// У завершённого назначения все запуски закрыты, а attempts_started
// проверяется триггером. За пределами страницы сохраняем total и пустой массив.
const resultAttemptPageSQL = `SELECT coalesce((
	SELECT jsonb_agg(page ORDER BY attempt_number) FROM (
		SELECT ` + resultAttemptColumns + `
		FROM test_assignment_attempts p WHERE p.assignment_id=a.id AND p.status='completed'
		ORDER BY p.attempt_number LIMIT $2 OFFSET $3
	) page
), '[]'::jsonb), a.attempts_started
FROM test_assignments a WHERE a.id=$1 AND a.status='completed'`

func (s pgAssignmentStore) resultAttemptPage(ctx context.Context, id string, q resultPageQuery) (testPage[resultAttempt], error) {
	var page testPage[resultAttempt]
	err := s.pool.QueryRow(ctx, resultAttemptPageSQL, id, q.limit, q.offset).Scan(&page.Items, &page.Total)
	return page, err
}

// Одним запросом читаем закреплённую публикацию, документ попытки и число
// текущих ответов. Очистки и повторные отправки не увеличивают счётчик.
const resultAttemptDetailSQL = `SELECT to_jsonb(summary), p.data, v.test_id::text, v.source_revision, v.data,` +
	resultSectionDataSQL + resultAttemptFrom

const resultSectionDataSQL = `p.current_position IS NULL,
	(SELECT jsonb_object_agg(section_id, to_jsonb(counts)) FROM (
		SELECT section_id, count(*) AS issued, count(answer) AS answered,
			(sum(max_score) * 10000)::bigint AS max_points
		FROM test_assignment_answers WHERE assignment_id=a.id AND attempt_id=p.id
		GROUP BY section_id
	) counts)
`

const resultAttemptFrom = `FROM test_assignments a
JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.status='completed'
JOIN test_versions v ON v.id=a.test_version_id AND v.test_id=a.test_id
CROSS JOIN LATERAL (SELECT ` + resultAttemptColumns + `) summary
WHERE a.id=$1 AND a.status='completed' AND p.id=$2`

type resultSectionCounts struct {
	Issued    int   `json:"issued"`
	Answered  int   `json:"answered"`
	MaxPoints int64 `json:"max_points"`
}

func (s pgAssignmentStore) resultAttemptByID(ctx context.Context, id, attemptID string) (resultAttemptDetail, error) {
	var out resultAttemptDetail
	var data attemptData
	var pub testPublication
	var raw json.RawMessage
	var counts map[string]resultSectionCounts
	var noPosition bool
	err := s.pool.QueryRow(ctx, resultAttemptDetailSQL, id, attemptID).Scan(
		&out.resultAttempt, &data, &pub.TestID, &pub.SourceRevision, &raw, &noPosition, &counts)
	if err != nil {
		return resultAttemptDetail{}, err
	}
	snapshot, problem := pub.readSnapshot(raw)
	if problem != nil {
		return resultAttemptDetail{}, errResultData
	}
	out.RequireAllSections = snapshot.Test.Data.RequireAllSections
	out.Sections, err = out.sections(snapshot.Sections, data, counts, noPosition)
	if err != nil {
		return resultAttemptDetail{}, err
	}
	return out, nil
}

// У закрытых на схеме 012 попыток нет итогов разделов. Если после переноса
// сотрудник продолжил попытку, её итоги сохранены в обычном формате.
func (d *attemptData) closedBefore013() bool {
	return d.Legacy && len(d.Results) == 0 && len(d.Sections) == 0
}

func (a resultAttempt) sections(published []snapshotSection, data attemptData, counts map[string]resultSectionCounts, noPosition bool) ([]resultSection, error) {
	if noPosition {
		if !data.closedBefore013() {
			return nil, errResultData
		}
		return []resultSection{}, nil
	}
	remaining, err := savedResultScore(a.Score, a.MaxScore, a.ScorePercent, a.IsPassed)
	if err != nil || len(data.Results) != len(published) || len(counts) != len(published) {
		return nil, errResultData
	}
	// Порядок и пороги определяет публикация, баллы и успешность берём
	// из results по UUID, без повторного сравнения округлённых процентов.
	results := make(map[string]attemptSectionResult, len(data.Results))
	for _, result := range data.Results {
		results[strings.ToLower(result.SectionID)] = result
	}
	sections := make([]resultSection, len(published))
	issued := 0
	for i, src := range published {
		id := strings.ToLower(src.ID)
		result, ok := results[id]
		n := counts[id]
		expected := len(src.Items)
		if src.SelectionCount != nil {
			expected = *src.SelectionCount
		}
		if !ok || n.Issued != expected {
			return nil, errResultData
		}
		part, err := savedResultScore(result.Score, result.MaxScore, result.ScorePercent, result.IsPassed)
		hasThreshold := src.PassingPercent != nil || src.passingPoints() != nil
		if err != nil || (result.IsPassed != nil) != hasThreshold || part.maxScore != n.MaxPoints ||
			part.score > remaining.score || part.maxScore > remaining.maxScore {
			return nil, errResultData
		}
		// Вычитаем в десятитысячных долях, чтобы даже повреждённые
		// суммы разделов не могли вызвать переполнение при сложении.
		remaining.score -= part.score
		remaining.maxScore -= part.maxScore
		issued += n.Issued
		sections[i] = resultSection{
			attemptSectionResult: result, SectionNumber: i + 1, Name: src.Name,
			IssuedCount: n.Issued, AnsweredCount: n.Answered,
			PassingPercent: src.PassingPercent, PassingPoints: src.passingPoints(),
		}
	}
	if remaining.score != 0 || remaining.maxScore != 0 || issued != a.IssuedCount ||
		!a.applySectionTimes(sections, data.Sections) {
		return nil, errResultData
	}
	return sections, nil
}

// Восстанавливаем единицы движка без пересчёта процента и успешности.
// Округлённый до порога процент не означает, что порог был достигнут.
func savedResultScore(points, maximum, percent testNumber, passed *bool) (testScore, error) {
	score, ok := testPassingPoints(points)
	maxScore, maxOK := testPassingPoints(maximum)
	units, percentOK := testPercent(percent)
	if !ok || !maxOK || !percentOK || maxScore == 0 || score > maxScore {
		return testScore{}, errResultData
	}
	return testScore{score: score, maxScore: maxScore, percent: units, passed: passed}, nil
}

// sections содержит только пройденную часть варианта, в порядке прохождения.
// При общем тайм-ауте у остальных разделов остаются итоги без отметок времени.
func (a resultAttempt) applySectionTimes(sections []resultSection, times []attemptSectionData) bool {
	if len(times) == 0 || len(times) > len(sections) {
		return false
	}
	last := times[len(times)-1]
	if !last.FinishedAt.Equal(a.FinishedAt) || last.FinishReason != a.FinishReason ||
		len(times) < len(sections) && a.FinishReason == attemptSubmitted {
		return false
	}
	start := a.StartedAt
	for i, saved := range times {
		part := &sections[i]
		if !strings.EqualFold(part.SectionID, saved.SectionID) || !saved.StartedAt.Equal(start) || saved.FinishedAt.Before(start) {
			return false
		}
		if i+1 < len(times) && saved.FinishReason != attemptSubmitted && saved.FinishReason != attemptTimeout {
			return false
		}
		us := saved.FinishedAt.UnixMicro() - saved.StartedAt.UnixMicro()
		duration := testNumber(fmt.Sprintf("%d.%06d", us/1_000_000, us%1_000_000))
		part.StartedAt, part.FinishedAt = &saved.StartedAt, &saved.FinishedAt
		part.DurationSeconds, part.FinishReason = &duration, &saved.FinishReason
		start = saved.FinishedAt
	}
	return true
}
