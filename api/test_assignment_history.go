package main

import "context"

// У массовой операции нет assignment_id. У одиночной выдачи совпадают
// обе ссылки, поэтому одну операцию выбираем по любому из двух условий.
// Страница и total используют один снимок даже при пустой странице.
const assignmentOperationHistorySQL = `WITH history AS NOT MATERIALIZED (
	SELECT o.id AS operation_id, o.action, o.created_at, o.actor_login,
		o.data->'before' AS before, o.data->'after' AS after,
		CASE WHEN o.action='cancel' THEN o.data->>'reason' END AS reason,
		CASE WHEN o.id=a.creation_operation_id THEN a.previous_assignment_id END AS previous_assignment_id
	FROM test_assignments a JOIN test_assignment_operations o
		ON o.assignment_id=a.id OR o.id=a.creation_operation_id
	WHERE a.id=$1
), page AS (
	SELECT * FROM history ORDER BY created_at DESC, operation_id DESC LIMIT $2 OFFSET $3
)
SELECT coalesce((SELECT jsonb_agg(page ORDER BY created_at DESC, operation_id DESC) FROM page), '[]'::jsonb),
	(SELECT count(*) FROM history)
FROM test_assignments WHERE id=$1`

func (s pgAssignmentStore) history(ctx context.Context, id string, limit, offset int) (testPage[assignmentHistoryItem], error) {
	var page testPage[assignmentHistoryItem]
	err := s.pool.QueryRow(ctx, assignmentOperationHistorySQL, id, limit, offset).Scan(&page.Items, &page.Total)
	return page, err
}
