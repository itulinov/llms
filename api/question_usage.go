package main

import "context"

type questionUsageItem struct {
	ID           string         `json:"id"`
	Code         *string        `json:"code"`
	Name         string         `json:"name"`
	SectionID    string         `json:"section_id"`
	SectionName  string         `json:"section_name"`
	Points       questionPoints `json:"points"`
	PointsSource string         `json:"points_source"`
	Status       string         `json:"status"`
}

type questionUsagePage struct {
	Items []questionUsageItem `json:"items"`
	Total int64               `json:"total"`
}

// Внешний запрос возвращает строку даже для пустой страницы, но только
// если сам вопрос существует в том же снимке, что и размещения.
const questionUsageSQL = `WITH matches AS (
	SELECT t.id, t.code, t.name, s.id AS section_id, s.name AS section_name,
		COALESCE(i.points, q.default_points) AS points,
		CASE WHEN i.points IS NULL THEN 'question' ELSE 'test' END AS points_source,
		t.status
	FROM test_questions i
	JOIN questions q ON q.id = i.question_id
	JOIN tests t ON t.id = i.test_id
	JOIN test_sections s ON s.id = i.section_id
	WHERE i.question_id = $1 AND ($2 = ''
		OR t.code ILIKE $2 ESCAPE '\' OR t.name ILIKE $2 ESCAPE '\'
		OR s.code ILIKE $2 ESCAPE '\' OR s.name ILIKE $2 ESCAPE '\')
), page AS (
	SELECT * FROM matches ORDER BY lower(name), id LIMIT $3 OFFSET $4
)
SELECT COALESCE((SELECT jsonb_agg(page ORDER BY lower(name), id) FROM page), '[]'::jsonb),
	(SELECT count(*) FROM matches)
FROM questions WHERE id = $1`

func (s pgQuestionStore) usage(ctx context.Context, id, q string, limit, offset int) (questionUsagePage, error) {
	var page questionUsagePage
	err := s.pool.QueryRow(ctx, questionUsageSQL, id, questionSearchPattern(q), limit, offset).
		Scan(&page.Items, &page.Total)
	return page, err
}
