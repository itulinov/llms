-- Банк вопросов, конструктор и последовательные публикации.
CREATE FUNCTION testing_document(doc jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT (jsonb_typeof(doc) = 'object'
        AND jsonb_typeof(doc->'schema_version') = 'number'
        AND doc->>'schema_version' ~ '^[1-9][0-9]*$') IS TRUE
$$;

CREATE TABLE questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text,
    title text NOT NULL CHECK (btrim(title) <> ''),
    type text NOT NULL DEFAULT 'multiple_choice' CHECK (type IN (
        'multiple_choice','multiple_response','gap_fill','numerical_fill_in_blank','match_item','order')),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','archive')),
    content text,
    default_points numeric(12,4) NOT NULL DEFAULT 1 CHECK (default_points > 0 AND default_points <> 'NaN'),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text,
    updated_by text,
    CHECK (NOT data ? 'answers' OR jsonb_typeof(data->'answers') = 'array'),
    CHECK (status <> 'active' OR NULLIF(btrim(content),'') IS NOT NULL)
);
COMMENT ON COLUMN questions.data IS 'Варианты со стабильными UUID, эталоны, правила проверки и обратная связь.';

CREATE TABLE tests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text,
    name text NOT NULL CHECK (btrim(name) <> ''),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','closed','archive')),
    access_mode text NOT NULL DEFAULT 'assigned' CHECK (access_mode IN ('assigned','open')),
    passing_percent numeric(5,2) CHECK (passing_percent BETWEEN 0 AND 100),
    time_limit_seconds integer CHECK (time_limit_seconds > 0),
    completion_period_days integer CHECK (completion_period_days > 0),
    result_validity_days integer CHECK (result_validity_days > 0),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text,
    updated_by text
);
COMMENT ON COLUMN tests.data IS 'Инструкции, навигация, таймеры, показ результатов и шкала оценок.';

CREATE TABLE test_sections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    code text,
    name text NOT NULL CHECK (btrim(name) <> ''),
    sort_order integer NOT NULL CHECK (sort_order > 0),
    selection_mode text NOT NULL DEFAULT 'all',
    selection_count integer,
    order_mode text NOT NULL DEFAULT 'sequential' CHECK (order_mode IN ('sequential','random')),
    passing_percent numeric(5,2) CHECK (passing_percent BETWEEN 0 AND 100),
    time_limit_seconds integer CHECK (time_limit_seconds > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    UNIQUE (test_id, id),
    UNIQUE (test_id, sort_order) DEFERRABLE,
    CHECK ((selection_mode = 'all' AND selection_count IS NULL)
        OR (selection_mode = 'random' AND selection_count IS NOT NULL AND selection_count > 0))
);

CREATE TABLE test_questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    section_id uuid NOT NULL,
    question_id uuid NOT NULL REFERENCES questions(id),
    sort_order integer NOT NULL CHECK (sort_order > 0),
    points numeric(12,4) CHECK (points > 0 AND points <> 'NaN'),
    is_required boolean NOT NULL DEFAULT false,
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    FOREIGN KEY (test_id, section_id) REFERENCES test_sections(test_id, id),
    UNIQUE (test_id, question_id),
    UNIQUE (section_id, sort_order) DEFERRABLE
);
COMMENT ON COLUMN test_questions.points IS 'NULL означает использование default_points при публикации.';
CREATE INDEX ix_test_questions_question ON test_questions(question_id, test_id);

CREATE TABLE test_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    version integer NOT NULL CHECK (version > 0),
    source_revision bigint NOT NULL CHECK (source_revision > 0),
    restored_from_version_id uuid,
    published_at timestamptz NOT NULL DEFAULT now(),
    published_by uuid NOT NULL REFERENCES accounts(id),
    published_by_login text NOT NULL CHECK (btrim(published_by_login) <> ''),
    data jsonb NOT NULL CHECK (testing_document(data)),
    UNIQUE (test_id, version),
    UNIQUE (test_id, id),
    FOREIGN KEY (test_id, restored_from_version_id) REFERENCES test_versions(test_id, id),
    CHECK (restored_from_version_id <> id)
);
COMMENT ON TABLE test_versions IS 'Неизменяемые снимки с эталонами ответов. Доступны только администраторам.';

CREATE FUNCTION testing_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'История % защищена от операции %', TG_TABLE_NAME, TG_OP USING ERRCODE = '23514';
END;
$$;
CREATE TRIGGER protect_version BEFORE UPDATE OR DELETE ON test_versions
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();

CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_versions
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

-- Восстановление копирует документ и исходную редакцию более ранней версии.
CREATE FUNCTION check_test_restore() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM test_versions v WHERE v.test_id = NEW.test_id
            AND v.id = NEW.restored_from_version_id AND v.version < NEW.version
            AND v.source_revision = NEW.source_revision AND v.data = NEW.data
    ) THEN
        RAISE EXCEPTION 'Публикация не совпадает с восстанавливаемой версией' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER check_restore AFTER INSERT ON test_versions
    FOR EACH ROW WHEN (NEW.restored_from_version_id IS NOT NULL)
    EXECUTE FUNCTION check_test_restore();

-- Редакция служит для сравнения, пропуски номеров при пакетной записи допустимы.
CREATE FUNCTION testing_revision() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.revision IS DISTINCT FROM OLD.revision AND NEW.revision IS DISTINCT FROM OLD.revision + 1 THEN
        RAISE EXCEPTION 'Недопустимая редакция' USING ERRCODE = '23514';
    END IF;
    NEW.revision := OLD.revision + 1;
    RETURN NEW;
END;
$$;

CREATE TRIGGER bump_revision BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER bump_revision BEFORE UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION testing_touch_parent() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.test_id <> OLD.test_id THEN
        RAISE EXCEPTION 'Нельзя менять тест у элемента конструктора' USING ERRCODE = '23514';
    END IF;
    UPDATE tests SET revision = revision + 1 WHERE id = coalesce(NEW.test_id, OLD.test_id);
    RETURN NULL;
END;
$$;
CREATE TRIGGER touch_parent AFTER INSERT OR UPDATE OR DELETE ON test_sections
    FOR EACH ROW EXECUTE FUNCTION testing_touch_parent();
CREATE TRIGGER touch_parent AFTER INSERT OR UPDATE OR DELETE ON test_questions
    FOR EACH ROW EXECUTE FUNCTION testing_touch_parent();

CREATE VIEW v_questions AS
SELECT q.id, q.code, q.title, q.type, q.status, q.default_points,
    coalesce(jsonb_array_length(q.data->'answers'), 0) AS answers_count,
    (SELECT count(*) FROM test_questions i WHERE i.question_id = q.id) AS tests_count,
    q.revision, q.created_at, q.updated_at, q.created_by, q.updated_by
FROM questions q;

-- Состав сравниваем по размещениям, редакции вопросов отдельно от редакции теста.
CREATE VIEW v_tests AS
SELECT t.id, t.code, t.name, t.status, t.access_mode,
    s.sections_count, s.questions_count, s.selected_questions_count,
    t.passing_percent, t.time_limit_seconds,
    v.version AS published_version, v.published_at,
    (v.source_revision IS DISTINCT FROM t.revision OR d.structure_changed) AS has_unpublished_changes,
    d.changed_questions_count > 0 AS has_changed_questions,
    s.has_archived_questions, d.changed_questions_count,
    (t.passing_percent IS NOT NULL AND s.sections_count > 0 AND s.valid) AS can_publish,
    t.revision
FROM tests t
LEFT JOIN LATERAL (
    SELECT version, published_at, source_revision, data FROM test_versions
    WHERE test_id = t.id ORDER BY version DESC LIMIT 1
) v ON true
CROSS JOIN LATERAL (
    SELECT count(*) AS sections_count,
        coalesce(sum(n.total), 0)::bigint AS questions_count,
        coalesce(sum(coalesce(b.selection_count, n.total)), 0)::bigint AS selected_questions_count,
        coalesce(bool_or(n.archived), false) AS has_archived_questions,
        bool_and(n.total > 0 AND n.active
            AND (b.selection_count IS NULL OR b.selection_count BETWEEN n.required_count AND n.total)) AS valid
    FROM test_sections b
    CROSS JOIN LATERAL (
        SELECT count(*) AS total, count(*) FILTER (WHERE i.is_required) AS required_count,
            bool_or(q.status = 'archive') AS archived, bool_and(q.status = 'active') AS active
        FROM test_questions i JOIN questions q ON q.id = i.question_id
        WHERE i.section_id = b.id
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
