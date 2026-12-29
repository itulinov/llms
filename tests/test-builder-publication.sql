-- Только для временной базы test-builder-e2e. Снимок хранит прежние версии
-- вопросов и размещений, включая баллы, независимо от будущих правок теста.
BEGIN;
INSERT INTO test_versions(test_id, version, source_revision, published_by, published_by_login, data)
SELECT t.id, 1, t.revision, a.id, a.login,
    jsonb_build_object('schema_version', 1, 'test', to_jsonb(t), 'sections', (
        SELECT jsonb_agg(to_jsonb(s) || jsonb_build_object('items', (
            SELECT jsonb_agg(to_jsonb(i) || jsonb_build_object(
                'question_revision', q.revision, 'question', to_jsonb(q),
                'effective_points', coalesce(i.points, q.default_points)
            ) ORDER BY i.sort_order)
            FROM test_questions i JOIN questions q ON q.id = i.question_id
            WHERE i.section_id = s.id
        )) ORDER BY s.sort_order)
        FROM test_sections s WHERE s.test_id = t.id
    ))
FROM tests t JOIN accounts a ON a.login = 'bootstrap'
JOIN v_tests v ON v.id = t.id
WHERE t.code = 'T-12' AND t.status = 'active' AND v.can_publish;
COMMIT;
