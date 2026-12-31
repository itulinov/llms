package main

import "context"

// У массовой операции нет assignment_id. У одиночной выдачи совпадают
// обе ссылки, поэтому одну операцию выбираем по любому из двух условий.
// Старое аннулирование показываем отдельно от операций. Наличие записи
// проверяем во всей истории, даже если страница пуста.
const assignmentOperationHistorySQL = `WITH history AS NOT MATERIALIZED (
	SELECT o.id AS operation_id, o.action, o.created_at, o.actor_login,
		o.data->'before' AS before, o.data->'after' AS after,
		CASE WHEN o.action IN ('cancel','invalidate') THEN o.data->>'reason' END AS reason,
		CASE WHEN o.action='invalidate' THEN o.accepted_revision END AS accepted_revision,
		CASE WHEN o.id=a.creation_operation_id THEN a.previous_assignment_id END AS previous_assignment_id
	FROM test_assignments a JOIN test_assignment_operations o
		ON o.assignment_id=a.id OR o.id=a.creation_operation_id
	WHERE a.id=$1
), page AS (
	SELECT * FROM history ORDER BY created_at DESC, operation_id DESC LIMIT $2 OFFSET $3
)
SELECT coalesce((SELECT jsonb_agg(page ORDER BY created_at DESC, operation_id DESC) FROM page), '[]'::jsonb),
	(SELECT count(*) FROM history),
	CASE WHEN a.invalidated_at IS NOT NULL AND NOT EXISTS (SELECT FROM history WHERE action='invalidate')
		THEN jsonb_build_object('invalidated_at', a.invalidated_at, 'invalidated_by', a.invalidated_by,
			'invalidated_by_login', u.login, 'invalidation_reason', a.invalidation_reason, 'revision', a.revision)
	END
FROM test_assignments a LEFT JOIN accounts u ON u.id=a.invalidated_by WHERE a.id=$1`

func (s pgAssignmentStore) history(ctx context.Context, id string, limit, offset int) (assignmentHistoryPage, error) {
	var page assignmentHistoryPage
	err := s.pool.QueryRow(ctx, assignmentOperationHistorySQL, id, limit, offset).
		Scan(&page.Items, &page.Total, &page.LegacyInvalidation)
	return page, err
}
