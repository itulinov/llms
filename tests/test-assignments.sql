-- Только для временной базы с одной опубликованной версией теста.
BEGIN;
WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Петров') RETURNING id)
INSERT INTO test_assignments(test_id, test_version_id, collaborator_id,
    source_type, creation_method, assignment_key)
SELECT v.test_id, v.id, person.id, 'manual', 'manual', k
FROM test_versions v CROSS JOIN person CROSS JOIN unnest(ARRAY['done', 'pending']) k;

UPDATE test_assignments SET status = 'in_progress', started_at = now()
WHERE assignment_key = 'done';

-- Один из допустимых наборов. Обязательные вопросы включены в размер выборки.
WITH issued AS (
    SELECT a.id, s.section, i.item, (i.item->>'effective_points')::numeric AS points
    FROM test_assignments a JOIN test_versions v ON v.id = a.test_version_id
    CROSS JOIN LATERAL jsonb_array_elements(v.data->'sections') s(section)
    CROSS JOIN LATERAL (
        SELECT item FROM jsonb_array_elements(s.section->'items') x(item)
        ORDER BY (item->>'is_required')::boolean DESC, (item->>'sort_order')::int
        LIMIT (s.section->>'selection_count')::int
    ) i
    WHERE a.assignment_key = 'done'
)
INSERT INTO test_assignment_answers(assignment_id, question_id, question_revision,
    section_id, item_id, position, max_score, score, is_correct, started_at, answered_at, answer)
SELECT id, (item->>'question_id')::uuid, (item->>'question_revision')::bigint,
    (section->>'id')::uuid, (item->>'id')::uuid,
    row_number() OVER (ORDER BY (section->>'sort_order')::int, (item->>'sort_order')::int),
    points, points, true, now(), now(), '{"schema_version":1,"text":"Ответ"}'
FROM issued;

UPDATE test_assignments a SET status = 'completed', finished_at = now(),
    finish_reason = 'submitted', score = r.total, max_score = r.total,
    score_percent = 100, is_passed = true, grade = 'Отлично'
FROM (SELECT assignment_id, sum(score) AS total FROM test_assignment_answers
      GROUP BY assignment_id) r
WHERE a.id = r.assignment_id;
COMMIT;
