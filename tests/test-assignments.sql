-- Только для временной базы с одной опубликованной версией теста.
BEGIN;
WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Петров') RETURNING id)
INSERT INTO test_assignments(test_id, test_version_id, collaborator_id,
    source_type, creation_method, assignment_key)
SELECT v.test_id, v.id, person.id, 'manual', 'manual', k
FROM test_versions v CROSS JOIN person CROSS JOIN unnest(ARRAY['done', 'pending']) k;

UPDATE test_assignments SET status = 'in_progress', started_at = now(), attempts_started = 1
WHERE assignment_key = 'done';

-- Один из допустимых наборов. Обязательные вопросы включены в размер выборки.
CREATE TEMP TABLE issued ON COMMIT DROP AS
    SELECT a.id, s.section, i.item, (i.item->>'effective_points')::numeric AS points,
        coalesce((i.item->>'effective_max_answer_attempts')::int,
            (i.item #>> '{question,data,settings,max_attempts}')::int, 1) AS answer_limit
    FROM test_assignments a JOIN test_versions v ON v.id = a.test_version_id
    CROSS JOIN LATERAL jsonb_array_elements(v.data->'sections') s(section)
    CROSS JOIN LATERAL (
        SELECT item FROM jsonb_array_elements(s.section->'items') x(item)
        ORDER BY (item->>'is_required')::boolean DESC, (item->>'sort_order')::int
        LIMIT (s.section->>'selection_count')::int
    ) i
    WHERE a.assignment_key = 'done';

INSERT INTO test_assignment_attempts(assignment_id, attempt_number, started_at, issued_count)
SELECT id, 1, now(), count(*) FROM issued GROUP BY id;
INSERT INTO test_assignment_answers(assignment_id, attempt_id, section_position, max_answer_attempts,
    question_id, question_revision,
    section_id, item_id, position, max_score, score, is_correct, started_at, answered_at, answer,
    attempts_used, answer_locked)
SELECT issued.id, p.id,
    row_number() OVER (PARTITION BY section->>'id' ORDER BY (item->>'sort_order')::int),
    answer_limit,
    (item->>'question_id')::uuid, (item->>'question_revision')::bigint,
    (section->>'id')::uuid, (item->>'id')::uuid,
    row_number() OVER (ORDER BY (section->>'sort_order')::int, (item->>'sort_order')::int),
    points, points, true, now(), now(), '{"schema_version":1,"text":"Ответ"}',
    (answer_limit > 1)::integer, answer_limit > 1
FROM issued JOIN test_assignment_attempts p ON p.assignment_id = issued.id;

INSERT INTO test_answer_attempts(assignment_answer_id, sequence_number, attempt_number,
    event_type, answer, is_correct, score, answered_at)
SELECT id, 1, nullif(attempts_used,0), 'submitted', answer, is_correct, score, answered_at
FROM test_assignment_answers;

UPDATE test_assignment_attempts p SET status = 'completed', finished_at = now(),
    finish_reason = 'submitted', score = r.total, max_score = r.total,
    score_percent = 100, is_passed = true, is_diagnostic = false, grade = 'Отлично'
FROM (SELECT attempt_id, sum(score) AS total FROM test_assignment_answers GROUP BY attempt_id) r
WHERE p.id = r.attempt_id;

UPDATE test_assignments a SET status = 'completed', finished_at = p.finished_at,
    finish_reason = p.finish_reason, score = p.score, max_score = p.max_score, credited_attempt_id = p.id,
    score_percent = p.score_percent, is_passed = p.is_passed, grade = p.grade
FROM test_assignment_attempts p WHERE a.id = p.assignment_id;

INSERT INTO test_assignment_commands(assignment_id, request_id, action, request_hash, attempt_id, accepted_revision)
SELECT id, gen_random_uuid(), 'finish', sha256(id::text::bytea), credited_attempt_id, revision
FROM test_assignments WHERE assignment_key = 'done';
COMMIT;
