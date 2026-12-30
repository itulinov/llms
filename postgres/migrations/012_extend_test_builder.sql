-- Существующие документы, редакции и неизменяемые публикации сохраняются.
ALTER TABLE tests
    ADD COLUMN passing_points numeric(18,4) CHECK (passing_points BETWEEN 0 AND 99999999999999.9999),
    ADD CONSTRAINT tests_passing_threshold_check CHECK (passing_percent IS NULL OR passing_points IS NULL);

ALTER TABLE test_sections
    ADD COLUMN passing_points numeric(18,4) CHECK (passing_points BETWEEN 0 AND 99999999999999.9999),
    ADD CONSTRAINT test_sections_passing_threshold_check CHECK (passing_percent IS NULL OR passing_points IS NULL);

ALTER TABLE test_questions
    ADD COLUMN max_answer_attempts integer CHECK (max_answer_attempts > 0);
COMMENT ON COLUMN test_questions.max_answer_attempts IS 'NULL означает наследование числа попыток ответа из банка вопросов.';

-- Незаданный числовой порог допускается в конструкторе, но блокирует публикацию.
CREATE FUNCTION testing_threshold_ready(mode text, percent_value numeric, points numeric, minimum numeric)
RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE mode
        WHEN 'none' THEN percent_value IS NULL AND points IS NULL
        WHEN 'percent' THEN percent_value IS NOT NULL AND points IS NULL
        WHEN 'points' THEN percent_value IS NULL AND points <= minimum
        ELSE false
    END IS TRUE
$$;

-- Состав сравниваем по размещениям, редакции вопросов отдельно от редакции теста.
CREATE OR REPLACE VIEW v_tests AS
SELECT t.id, t.code, t.name, t.status, t.access_mode,
    s.sections_count, s.questions_count, s.selected_questions_count,
    t.passing_percent, t.time_limit_seconds,
    v.version AS published_version, v.published_at,
    (v.source_revision IS DISTINCT FROM t.revision OR d.structure_changed) AS has_unpublished_changes,
    d.changed_questions_count > 0 AS has_changed_questions,
    s.has_archived_questions, d.changed_questions_count,
    (s.sections_count > 0 AND s.valid
        AND testing_threshold_ready(m.passing_mode, t.passing_percent, t.passing_points, s.minimum_points)) AS can_publish,
    t.revision, m.passing_mode, t.passing_points
FROM tests t
CROSS JOIN LATERAL (
    -- У старого теста отсутствие процента всегда означает незавершённый порог.
    -- Сравниваем версии как текст без приведений произвольного JSONB к integer.
    SELECT CASE t.data->>'schema_version'
        WHEN '1' THEN 'percent'
        WHEN '2' THEN t.data->>'passing_mode'
    END AS passing_mode
) m
LEFT JOIN LATERAL (
    SELECT version, published_at, source_revision, data FROM test_versions
    WHERE test_id = t.id ORDER BY version DESC LIMIT 1
) v ON true
CROSS JOIN LATERAL (
    SELECT count(*) AS sections_count,
        coalesce(sum(n.total), 0)::bigint AS questions_count,
        coalesce(sum(coalesce(b.selection_count, n.total)), 0)::bigint AS selected_questions_count,
        coalesce(bool_or(n.archived), false) AS has_archived_questions,
        sum(n.minimum_points) AS minimum_points,
        bool_and(n.total > 0 AND n.valid
            AND (b.selection_count IS NULL OR b.selection_count BETWEEN n.required_count AND n.total)
            AND CASE b.data->>'schema_version'
                WHEN '1' THEN b.passing_points IS NULL
                WHEN '2' THEN t.data->>'schema_version' = '2' AND testing_threshold_ready(
                    b.data->>'passing_mode', b.passing_percent, b.passing_points, n.minimum_points)
                ELSE false
            END) AS valid
    FROM test_sections b
    CROSS JOIN LATERAL (
        SELECT count(*) AS total, count(*) FILTER (WHERE is_required) AS required_count,
            bool_or(status = 'archive') AS archived, bool_and(valid) AS valid,
            sum(effective_points) FILTER (WHERE b.selection_count IS NULL OR pos <= b.selection_count) AS minimum_points
        FROM (
            -- Сначала все обязательные вопросы, затем самые дешёвые до размера выборки.
            SELECT i.is_required, q.status, coalesce(i.points, q.default_points) AS effective_points,
                row_number() OVER (ORDER BY i.is_required DESC, coalesce(i.points, q.default_points)) AS pos,
                q.status = 'active' AND q.data->>'schema_version' IN ('1','2')
                    AND i.data->>'schema_version' = '1'
                    AND (i.max_answer_attempts IS NULL OR t.data->>'schema_version' = '2') AS valid
            FROM test_questions i JOIN questions q ON q.id = i.question_id
            WHERE i.section_id = b.id
        ) items
    ) n
    WHERE b.test_id = t.id
) s
CROSS JOIN LATERAL (
    SELECT coalesce(bool_or(c.id IS DISTINCT FROM p.item->>'id'
        OR c.section_id IS DISTINCT FROM p.section_id
        OR c.question_id IS DISTINCT FROM p.item->>'question_id'), false) AS structure_changed,
        count(*) FILTER (WHERE c.revision IS DISTINCT FROM p.item->>'question_revision'
            AND c.id IS NOT NULL AND p.item IS NOT NULL) AS changed_questions_count
    FROM (
        SELECT i.id::text, i.section_id::text, i.question_id::text, q.revision::text
        FROM test_questions i JOIN questions q ON q.id = i.question_id WHERE i.test_id = t.id
    ) c
    FULL JOIN (
        SELECT b->>'id' AS section_id, item
        FROM jsonb_path_query(v.data, 'strict $.sections[*]', '{}', true) b
        CROSS JOIN jsonb_path_query(b, 'strict $.items[*]', '{}', true) item
    ) p ON c.question_id = p.item->>'question_id'
) d;
