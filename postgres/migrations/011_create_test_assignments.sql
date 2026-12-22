-- Одно назначение даёт право на одно прохождение. Повтор требует нового ключа.
CREATE TABLE test_assignments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    test_version_id uuid NOT NULL,
    collaborator_id uuid NOT NULL REFERENCES collaborators(id),
    source_type text NOT NULL CHECK (source_type IN (
        'manual','self','adaptation','course','learning_program','assessment','rule','schedule','api')),
    source_id uuid,
    source_item_id uuid,
    creation_method text NOT NULL CHECK (creation_method IN ('manual','automatic','self','api')),
    assigned_by uuid REFERENCES accounts(id),
    assignment_key text NOT NULL UNIQUE CHECK (btrim(assignment_key) <> ''),
    status text NOT NULL DEFAULT 'assigned' CHECK (
        status IN ('assigned','in_progress','completed','expired','cancelled')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    assigned_at timestamptz NOT NULL DEFAULT now(),
    available_from timestamptz,
    due_at timestamptz,
    time_limit_seconds integer CHECK (time_limit_seconds > 0),
    started_at timestamptz,
    expires_at timestamptz,
    next_timeout_at timestamptz,
    last_activity_at timestamptz,
    finished_at timestamptz,
    valid_until timestamptz,
    score numeric(18,4),
    max_score numeric(18,4) CHECK (max_score > 0 AND max_score <> 'NaN'),
    score_percent numeric(5,2) CHECK (score_percent BETWEEN 0 AND 100),
    is_passed boolean,
    grade text,
    finish_reason text CHECK (finish_reason IN ('submitted','timeout','deadline','cancelled')),
    invalidated_at timestamptz,
    invalidated_by uuid REFERENCES accounts(id),
    invalidation_reason text,
    collaborator_fullname text,
    position_id uuid,
    position_name text,
    subdivision_id uuid,
    subdivision_name text,
    org_id uuid,
    org_name text,
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (test_id, test_version_id) REFERENCES test_versions(test_id, id),
    CHECK (available_from < due_at),
    CHECK (started_at <= finished_at),
    CHECK (score IS NULL OR (max_score IS NOT NULL AND score BETWEEN 0 AND max_score)),
    CHECK ((status IN ('assigned','expired') AND started_at IS NULL)
        OR (status IN ('in_progress','completed') AND started_at IS NOT NULL)
        OR status = 'cancelled'),
    CHECK (status NOT IN ('assigned','in_progress') OR (finished_at IS NULL AND finish_reason IS NULL)),
    CHECK (status <> 'expired' OR finish_reason IS NULL OR finish_reason = 'deadline'),
    CHECK (status <> 'cancelled' OR finish_reason IS NULL OR finish_reason = 'cancelled'),
    CHECK ((status = 'completed' AND finished_at IS NOT NULL AND score IS NOT NULL
            AND max_score IS NOT NULL AND score_percent IS NOT NULL AND is_passed IS NOT NULL
            AND finish_reason IS NOT NULL AND finish_reason <> 'cancelled')
        OR (status <> 'completed' AND score IS NULL AND score_percent IS NULL AND is_passed IS NULL
            AND grade IS NULL AND valid_until IS NULL)),
    CHECK ((invalidated_at IS NULL AND invalidated_by IS NULL AND invalidation_reason IS NULL)
        OR (invalidated_at IS NOT NULL AND status = 'completed' AND invalidated_by IS NOT NULL
            AND NULLIF(btrim(invalidation_reason),'') IS NOT NULL))
);
COMMENT ON COLUMN test_assignments.assignment_key IS 'Стабильный ключ операции, независимый от номера публикации.';
COMMENT ON COLUMN test_assignments.source_item_id IS 'Экземпляр этапа процесса сотрудника, без ссылки на шаблон.';
COMMENT ON COLUMN test_assignments.data IS 'Текущая позиция, состояние, время и результаты разделов.';

CREATE INDEX ix_test_assignments_active ON test_assignments(collaborator_id, due_at)
    WHERE status IN ('assigned','in_progress');
CREATE INDEX ix_test_assignments_history ON test_assignments(collaborator_id, finished_at DESC)
    WHERE status = 'completed';
CREATE INDEX ix_test_assignments_self ON test_assignments(collaborator_id, test_id)
    WHERE source_type = 'self';
CREATE INDEX ix_test_assignments_timeout ON test_assignments(next_timeout_at)
    WHERE status = 'in_progress' AND next_timeout_at IS NOT NULL;
CREATE INDEX ix_test_assignments_due ON test_assignments(due_at)
    WHERE status = 'assigned' AND due_at IS NOT NULL;
CREATE INDEX ix_test_assignments_source ON test_assignments(source_type, source_id, source_item_id);
CREATE INDEX ix_test_assignments_version ON test_assignments(test_version_id);

-- Идентификаторы и редакции относятся к снимку публикации, а не к текущему банку.
CREATE TABLE test_assignment_answers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    assignment_id uuid NOT NULL REFERENCES test_assignments(id),
    question_id uuid NOT NULL,
    question_revision bigint NOT NULL CHECK (question_revision > 0),
    section_id uuid NOT NULL,
    item_id uuid NOT NULL,
    position integer NOT NULL CHECK (position > 0),
    score numeric(12,4) CHECK (score BETWEEN 0 AND max_score),
    max_score numeric(12,4) NOT NULL CHECK (max_score > 0 AND max_score <> 'NaN'),
    is_correct boolean,
    started_at timestamptz,
    answered_at timestamptz,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    answer jsonb CHECK (testing_document(answer)),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    UNIQUE (assignment_id, item_id),
    UNIQUE (assignment_id, position),
    CHECK (answer IS NULL OR started_at IS NOT NULL),
    CHECK (answer IS NOT NULL OR (is_correct IS NULL AND coalesce(score,0) = 0)),
    CHECK (started_at <= answered_at)
);
COMMENT ON COLUMN test_assignment_answers.data IS 'Порядок вариантов и настройки, зафиксированные при запуске.';
CREATE INDEX ix_test_answers_question ON test_assignment_answers(question_id, question_revision);
CREATE INDEX ix_test_answers_section ON test_assignment_answers(assignment_id, section_id);

CREATE FUNCTION guard_test_assignment() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'assigned' THEN
            RAISE EXCEPTION 'Начальный статус назначения — assigned' USING ERRCODE = '23514';
        END IF;
        RETURN NEW;
    END IF;

    IF (NEW.id, NEW.test_id, NEW.test_version_id, NEW.collaborator_id, NEW.assignment_key,
        NEW.source_type, NEW.source_id, NEW.source_item_id, NEW.creation_method,
        NEW.assigned_by, NEW.assigned_at, NEW.created_at)
        IS DISTINCT FROM
       (OLD.id, OLD.test_id, OLD.test_version_id, OLD.collaborator_id, OLD.assignment_key,
        OLD.source_type, OLD.source_id, OLD.source_item_id, OLD.creation_method,
        OLD.assigned_by, OLD.assigned_at, OLD.created_at) THEN
        RAISE EXCEPTION 'Нельзя изменить источник или идентификаторы назначения' USING ERRCODE = '23514';
    END IF;

    IF OLD.status = 'completed' THEN
        -- Сравнение всей строки защищает и будущие поля результата.
        IF OLD.invalidated_at IS NOT NULL OR NEW.invalidated_at IS NULL
            OR (to_jsonb(NEW) - ARRAY['invalidated_at','invalidated_by','invalidation_reason','revision','updated_at'])
            IS DISTINCT FROM
               (to_jsonb(OLD) - ARRAY['invalidated_at','invalidated_by','invalidation_reason','revision','updated_at']) THEN
            RAISE EXCEPTION 'Допускается только однократное аннулирование' USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.invalidated_at IS NOT NULL OR NOT (
        (OLD.status = 'assigned' AND NEW.status IN ('assigned','in_progress','expired','cancelled'))
        OR (OLD.status = 'in_progress' AND NEW.status IN ('in_progress','completed','cancelled'))
    ) THEN
        RAISE EXCEPTION 'Недопустимый переход % → %', OLD.status, NEW.status USING ERRCODE = '23514';
    END IF;

    IF OLD.status = 'assigned' AND NEW.status = 'in_progress' THEN
        SELECT fullname, position_id, position_name, position_parent_id, position_parent_name, org_id, org_name
        INTO STRICT NEW.collaborator_fullname, NEW.position_id, NEW.position_name,
            NEW.subdivision_id, NEW.subdivision_name, NEW.org_id, NEW.org_name
        FROM v_collaborators WHERE id = NEW.collaborator_id;
    ELSIF (NEW.started_at, NEW.collaborator_fullname, NEW.position_id, NEW.position_name,
           NEW.subdivision_id, NEW.subdivision_name, NEW.org_id, NEW.org_name)
        IS DISTINCT FROM
          (OLD.started_at, OLD.collaborator_fullname, OLD.position_id, OLD.position_name,
           OLD.subdivision_id, OLD.subdivision_name, OLD.org_id, OLD.org_name) THEN
        RAISE EXCEPTION 'Момент запуска и кадровый снимок неизменяемы' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER guard_assignment BEFORE INSERT OR UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION guard_test_assignment();
CREATE TRIGGER prevent_delete BEFORE DELETE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER bump_revision BEFORE UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Приложение сначала блокирует назначение, затем ответы в порядке position.
CREATE FUNCTION guard_test_answer() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND (
        (NEW.id, NEW.assignment_id, NEW.question_id, NEW.question_revision, NEW.section_id,
         NEW.item_id, NEW.position, NEW.max_score, NEW.data)
        IS DISTINCT FROM
        (OLD.id, OLD.assignment_id, OLD.question_id, OLD.question_revision, OLD.section_id,
         OLD.item_id, OLD.position, OLD.max_score, OLD.data)
        OR (OLD.started_at IS NOT NULL AND NEW.started_at IS DISTINCT FROM OLD.started_at)
    ) THEN
        RAISE EXCEPTION 'Нельзя изменить выданный вариант' USING ERRCODE = '23514';
    END IF;
    PERFORM 1 FROM test_assignments WHERE id = NEW.assignment_id AND status = 'in_progress' FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Ответы доступны для записи только во время прохождения' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER guard_answer BEFORE INSERT OR UPDATE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION guard_test_answer();
CREATE TRIGGER prevent_delete BEFORE DELETE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER bump_revision BEFORE UPDATE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION testing_revision();

CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignments
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignment_answers
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

CREATE VIEW v_test_assignments AS
SELECT a.id, a.collaborator_id,
    CASE WHEN a.started_at IS NULL THEN c.fullname ELSE a.collaborator_fullname END AS collaborator_fullname,
    CASE WHEN a.started_at IS NULL THEN c.position_id ELSE a.position_id END AS position_id,
    CASE WHEN a.started_at IS NULL THEN c.position_name ELSE a.position_name END AS position_name,
    CASE WHEN a.started_at IS NULL THEN c.position_parent_id ELSE a.subdivision_id END AS subdivision_id,
    CASE WHEN a.started_at IS NULL THEN c.position_parent_name ELSE a.subdivision_name END AS subdivision_name,
    CASE WHEN a.started_at IS NULL THEN c.org_id ELSE a.org_id END AS org_id,
    CASE WHEN a.started_at IS NULL THEN c.org_name ELSE a.org_name END AS org_name,
    a.test_id, v.data #>> '{test,name}' AS test_name, a.test_version_id, v.version,
    a.source_type, a.source_id, a.source_item_id, a.creation_method, a.assigned_by, a.assignment_key,
    a.status, a.assigned_at, a.available_from, a.due_at, a.time_limit_seconds, a.started_at,
    a.expires_at, a.next_timeout_at, a.last_activity_at, a.finished_at, a.finish_reason,
    a.score, a.max_score, a.score_percent, a.is_passed, a.grade, a.valid_until,
    a.invalidated_at IS NOT NULL AS is_invalidated, a.invalidated_at, a.invalidated_by,
    a.invalidation_reason, a.revision, a.created_at, a.updated_at
FROM test_assignments a
JOIN test_versions v ON v.id = a.test_version_id
LEFT JOIN v_collaborators c ON c.id = a.collaborator_id AND a.started_at IS NULL;

CREATE VIEW v_test_results AS
SELECT a.*, extract(epoch FROM finished_at - started_at) AS duration_seconds,
    (valid_until IS NULL OR valid_until > now()) AS is_current
FROM v_test_assignments a
WHERE status = 'completed' AND invalidated_at IS NULL;

CREATE VIEW v_test_question_statistics AS
SELECT counts.*,
    round(100.0 * correct_count / issued_count, 2) AS correct_percent_total,
    round(100.0 * correct_count / NULLIF(answered_count, 0), 2) AS correct_percent_answered
FROM (
    SELECT a.question_id, a.question_revision,
        count(*) AS issued_count,
        count(*) FILTER (WHERE a.started_at IS NOT NULL) AS opened_count,
        count(*) FILTER (WHERE a.answer IS NOT NULL) AS answered_count,
        count(*) FILTER (WHERE a.answer IS NULL) AS skipped_count,
        count(*) FILTER (WHERE a.started_at IS NOT NULL AND a.answer IS NULL) AS opened_skipped_count,
        count(*) FILTER (WHERE a.started_at IS NULL) AS not_opened_count,
        count(*) FILTER (WHERE a.is_correct IS TRUE) AS correct_count
    FROM test_assignment_answers a JOIN test_assignments t ON t.id = a.assignment_id
    WHERE t.status = 'completed' AND t.invalidated_at IS NULL
    GROUP BY a.question_id, a.question_revision
) counts;
