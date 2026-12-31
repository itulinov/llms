-- Применять одной транзакцией. Порядок блокировок тот же, что при запуске.
LOCK TABLE test_assignments, test_assignment_attempts IN ACCESS EXCLUSIVE MODE;

-- До 014 фактический срок после запуска не менялся. Перенос не является
-- новой редакцией попытки, в том числе уже закрытой или перенесённой из 012.
ALTER TABLE test_assignment_attempts
    ADD COLUMN effective_due_at timestamptz,
    DISABLE TRIGGER guard_attempt,
    DISABLE TRIGGER bump_revision,
    DISABLE TRIGGER set_updated_at;
UPDATE test_assignment_attempts p SET effective_due_at = a.effective_due_at
FROM test_assignments a WHERE a.id = p.assignment_id AND a.effective_due_at IS NOT NULL;
ALTER TABLE test_assignment_attempts
    ENABLE TRIGGER guard_attempt,
    ENABLE TRIGGER bump_revision,
    ENABLE TRIGGER set_updated_at;
COMMENT ON COLUMN test_assignment_attempts.effective_due_at IS 'Фактический срок назначения при запуске с учётом продлений до закрытия этой попытки.';

-- Журнал подтверждённых операций. При массовой выдаче назначения связаны
-- с общей записью по creation_operation_id, общей редакции у них нет.
CREATE TABLE test_assignment_operations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    action text NOT NULL CHECK (action IN ('create','bulk_create','reassign','self_assign','update','extend','cancel')),
    actor_account_id uuid REFERENCES accounts(id),
    actor_collaborator_id uuid REFERENCES collaborators(id),
    actor_login text NOT NULL CHECK (actor_login ~ '[^[:space:]]'),
    idempotency_key uuid NOT NULL,
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    assignment_id uuid REFERENCES test_assignments(id),
    accepted_revision bigint CHECK (accepted_revision > 0),
    created_count integer NOT NULL,
    data jsonb NOT NULL CHECK (testing_document(data) AND data->>'schema_version' = '1'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT assignment_operation_actor CHECK (
        (action = 'self_assign' AND actor_account_id IS NULL AND actor_collaborator_id IS NOT NULL)
        OR (action <> 'self_assign' AND actor_account_id IS NOT NULL AND actor_collaborator_id IS NULL)),
    CONSTRAINT assignment_operation_key UNIQUE NULLS NOT DISTINCT (actor_account_id, actor_collaborator_id, idempotency_key),
    CONSTRAINT assignment_operation_result CHECK (
        (action = 'bulk_create' AND assignment_id IS NULL AND accepted_revision IS NULL AND created_count > 0)
        OR (action <> 'bulk_create' AND assignment_id IS NOT NULL AND accepted_revision IS NOT NULL
            AND created_count = CASE WHEN action IN ('create','reassign','self_assign') THEN 1 ELSE 0 END)),
    CONSTRAINT assignment_cancel_reason CHECK (action <> 'cancel'
        OR (jsonb_typeof(data->'reason') = 'string' AND data->>'reason' ~ '[^[:space:]]') IS TRUE)
);
COMMENT ON COLUMN test_assignment_operations.data IS 'Подтверждение операции и параметры до и после изменения. Для отмены обязателен reason.';
CREATE INDEX ix_test_operations_history ON test_assignment_operations(assignment_id, created_at DESC, id DESC)
    WHERE assignment_id IS NOT NULL;
CREATE TRIGGER protect_operation BEFORE UPDATE OR DELETE ON test_assignment_operations
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignment_operations
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

-- Сначала записываются назначения, затем подтверждение с фактическим
-- количеством строк. До COMMIT ссылка на операцию должна разрешиться.
ALTER TABLE test_assignments
    ADD COLUMN creation_operation_id uuid REFERENCES test_assignment_operations(id) DEFERRABLE INITIALLY DEFERRED,
    ADD COLUMN previous_assignment_id uuid,
    ADD CONSTRAINT assignment_recipient UNIQUE (collaborator_id, test_id, id),
    ADD CONSTRAINT assignment_previous_fk FOREIGN KEY (collaborator_id, test_id, previous_assignment_id)
        REFERENCES test_assignments(collaborator_id, test_id, id),
    ADD CONSTRAINT assignment_previous CHECK (previous_assignment_id IS NULL
        OR (creation_operation_id IS NOT NULL AND previous_assignment_id <> id));

-- Старые пересекающиеся назначения остаются доступны. При выдаче нужно
-- также проверять строки без операции под блокировкой сотрудника.
CREATE UNIQUE INDEX ix_test_assignments_unfinished ON test_assignments(collaborator_id, test_id)
    WHERE creation_operation_id IS NOT NULL AND status IN ('assigned','in_progress');
CREATE INDEX ix_test_assignments_date ON test_assignments(assigned_at DESC, id DESC);
CREATE INDEX ix_test_assignments_test ON test_assignments(test_id, assigned_at DESC, id DESC);
CREATE INDEX ix_test_assignments_person ON test_assignments(collaborator_id, assigned_at DESC, id DESC);
CREATE INDEX ix_test_assignments_status ON test_assignments(status, assigned_at DESC, id DESC);
CREATE INDEX ix_test_assignments_operation ON test_assignments(creation_operation_id, assigned_at DESC, id DESC)
    WHERE creation_operation_id IS NOT NULL;

-- Проверяем весь пакет один раз при записи подтверждения. К уже принятой
-- операции нельзя дописать получателя (см. guard_test_assignment).
CREATE FUNCTION guard_assignment_operation() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    recipients bigint;
    publications bigint;
    valid_origin boolean;
BEGIN
    SELECT count(*), count(DISTINCT a.test_version_id),
        bool_and((NEW.assignment_id IS NULL OR a.id = NEW.assignment_id)
            AND a.assigned_by IS NOT DISTINCT FROM NEW.actor_account_id
            AND a.source_id IS NULL AND a.source_item_id IS NULL AND a.source_type = a.creation_method
            AND CASE NEW.action
                WHEN 'self_assign' THEN a.source_type = 'self' AND a.collaborator_id = NEW.actor_collaborator_id
                WHEN 'bulk_create' THEN a.source_type = 'manual'
                ELSE a.source_type = 'manual' AND (a.previous_assignment_id IS NOT NULL) = (NEW.action = 'reassign')
            END)
    INTO recipients, publications, valid_origin
    FROM test_assignments a WHERE a.creation_operation_id = NEW.id;
    IF recipients <> NEW.created_count OR publications > 1 OR valid_origin IS FALSE THEN
        RAISE EXCEPTION 'Операция не соответствует созданным назначениям' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER guard_operation AFTER INSERT ON test_assignment_operations
    FOR EACH ROW EXECUTE FUNCTION guard_assignment_operation();

CREATE OR REPLACE FUNCTION guard_test_assignment() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    period_end timestamptz;
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'assigned' OR NEW.effective_due_at IS NOT NULL THEN
            RAISE EXCEPTION 'Начальный статус назначения — assigned' USING ERRCODE = '23514';
        END IF;
        IF NEW.creation_operation_id IS NOT NULL AND EXISTS (
            SELECT FROM test_assignment_operations WHERE id = NEW.creation_operation_id
        ) THEN
            RAISE EXCEPTION 'Операция создания уже подтверждена' USING ERRCODE = '23514';
        END IF;
        IF NEW.previous_assignment_id IS NOT NULL AND EXISTS (
            SELECT FROM test_assignments WHERE id = NEW.previous_assignment_id AND status IN ('assigned','in_progress')
        ) THEN
            RAISE EXCEPTION 'Предыдущее назначение ещё не закрыто' USING ERRCODE = '23514';
        END IF;
        RETURN NEW;
    END IF;

    IF (NEW.id, NEW.test_id, NEW.test_version_id, NEW.collaborator_id, NEW.assignment_key,
        NEW.source_type, NEW.source_id, NEW.source_item_id, NEW.creation_method,
        NEW.assigned_by, NEW.assigned_at, NEW.created_at, NEW.creation_operation_id, NEW.previous_assignment_id)
        IS DISTINCT FROM
       (OLD.id, OLD.test_id, OLD.test_version_id, OLD.collaborator_id, OLD.assignment_key,
        OLD.source_type, OLD.source_id, OLD.source_item_id, OLD.creation_method,
        OLD.assigned_by, OLD.assigned_at, OLD.created_at, OLD.creation_operation_id, OLD.previous_assignment_id) THEN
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
    ELSIF OLD.started_at IS NULL AND NEW.effective_due_at IS NOT NULL THEN
        RAISE EXCEPTION 'Фактический срок определяется при запуске' USING ERRCODE = '23514';
    END IF;

    IF OLD.started_at IS NOT NULL AND (NEW.available_from, NEW.time_limit_seconds)
        IS DISTINCT FROM (OLD.available_from, OLD.time_limit_seconds) THEN
        RAISE EXCEPTION 'Начало доступности и лимит времени нельзя изменить после запуска' USING ERRCODE = '23514';
    END IF;
    IF OLD.started_at IS NOT NULL AND (NEW.due_at, NEW.effective_due_at)
        IS DISTINCT FROM (OLD.due_at, OLD.effective_due_at) THEN
        -- Срок должен действовать хотя бы на начало транзакции. После
        -- блокировок движок дополнительно обрабатывает наступившие таймеры.
        SELECT OLD.started_at + (data #>> '{test,completion_period_days}')::integer * interval '24 hours'
        INTO period_end FROM test_versions
        WHERE id = OLD.test_version_id AND data #>> '{test,data,schema_version}' = '2';
        IF (NEW.status = 'in_progress' AND OLD.effective_due_at > now() AND NEW.due_at > OLD.due_at
            AND NEW.effective_due_at > OLD.effective_due_at
            AND NEW.effective_due_at = least(NEW.due_at, period_end)) IS NOT TRUE
            OR (to_jsonb(NEW) - ARRAY['due_at','effective_due_at','expires_at','next_timeout_at','revision','updated_at'])
            IS DISTINCT FROM
               (to_jsonb(OLD) - ARRAY['due_at','effective_due_at','expires_at','next_timeout_at','revision','updated_at']) THEN
            RAISE EXCEPTION 'После запуска разрешено только продление срока назначения' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION guard_test_attempt() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    previous test_assignment_attempts;
    assignment_due timestamptz;
    publication uuid;
    seconds integer;
    expiry timestamptz;
BEGIN
    SELECT effective_due_at, test_version_id, time_limit_seconds INTO assignment_due, publication, seconds
    FROM test_assignments WHERE id = NEW.assignment_id AND status = 'in_progress' FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Назначение не открыто для прохождения' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'INSERT' THEN
        -- Клиенты схемы 013 не указывают срок в INSERT.
        NEW.effective_due_at := coalesce(NEW.effective_due_at, assignment_due);
        SELECT * INTO previous FROM test_assignment_attempts
        WHERE assignment_id = NEW.assignment_id ORDER BY attempt_number DESC LIMIT 1;
        IF NEW.status <> 'in_progress' OR NEW.issued_count < 1 OR NEW.data ? 'legacy'
            OR NEW.effective_due_at IS DISTINCT FROM assignment_due
            OR NEW.attempt_number <> coalesce(previous.attempt_number, 0)::bigint + 1
            OR previous.status <> 'completed' OR previous.data ? 'legacy'
            OR NEW.started_at < previous.finished_at THEN
            RAISE EXCEPTION 'Недопустимый запуск попытки' USING ERRCODE = '23514';
        END IF;
    ELSIF OLD.status <> 'in_progress' OR
         (NEW.id, NEW.assignment_id, NEW.attempt_number, NEW.started_at,
          NEW.issued_count, NEW.created_at, NEW.data->'legacy') IS DISTINCT FROM
         (OLD.id, OLD.assignment_id, OLD.attempt_number, OLD.started_at,
          OLD.issued_count, OLD.created_at, OLD.data->'legacy') THEN
        RAISE EXCEPTION 'Нельзя изменить запуск или закрытую попытку' USING ERRCODE = '23514';
    ELSIF (NEW.effective_due_at, NEW.expires_at) IS DISTINCT FROM (OLD.effective_due_at, OLD.expires_at) THEN
        -- Только hard ограничивает таймер попытки сроком назначения.
        -- Лимит всегда отсчитывается от исходного запуска этой попытки.
        SELECT CASE WHEN data #>> '{test,data,deadline_policy}' = 'hard'
            THEN least(NEW.effective_due_at, OLD.started_at +
                coalesce(seconds, (data #>> '{test,time_limit_seconds}')::integer) * interval '1 second')
            ELSE OLD.expires_at END
        INTO STRICT expiry FROM test_versions WHERE id = publication;
        IF (NEW.status = 'in_progress' AND NEW.effective_due_at > OLD.effective_due_at) IS NOT TRUE
            OR NEW.expires_at IS DISTINCT FROM expiry
            OR (to_jsonb(NEW) - ARRAY['effective_due_at','expires_at','revision','updated_at'])
            IS DISTINCT FROM
               (to_jsonb(OLD) - ARRAY['effective_due_at','expires_at','revision','updated_at']) THEN
            RAISE EXCEPTION 'Недопустимое изменение срока попытки' USING ERRCODE = '23514';
        END IF;
    ELSIF NEW.status <> 'in_progress' AND NEW.effective_due_at IS DISTINCT FROM assignment_due THEN
        RAISE EXCEPTION 'Срок закрываемой попытки не соответствует назначению' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION check_assignment_attempts() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    aid uuid;
    a test_assignments;
    latest test_assignment_attempts;
    credit test_assignment_attempts;
BEGIN
    IF TG_TABLE_NAME = 'test_assignments' THEN
        aid := NEW.id;
    ELSE
        aid := NEW.assignment_id;
        IF TG_OP = 'INSERT' AND (NEW.issued_count <>
            (SELECT count(*) FROM test_assignment_answers WHERE attempt_id = NEW.id) OR EXISTS (
                SELECT FROM test_assignment_answers WHERE attempt_id = NEW.id
                GROUP BY section_id HAVING count(*) <> max(section_position)
            )) THEN
            RAISE EXCEPTION 'Вариант записан не полностью' USING ERRCODE = '23514';
        END IF;
    END IF;
    SELECT * INTO STRICT a FROM test_assignments WHERE id = aid;
    SELECT * INTO latest FROM test_assignment_attempts
    WHERE assignment_id = aid ORDER BY attempt_number DESC LIMIT 1;
    IF a.attempts_started <> coalesce(latest.attempt_number, 0)
        OR (a.attempts_started > 0 AND a.started_at IS DISTINCT FROM
            (SELECT started_at FROM test_assignment_attempts WHERE assignment_id = aid AND attempt_number = 1))
        OR (latest.status = 'in_progress' AND (a.status <> 'in_progress' OR a.next_attempt_at IS NOT NULL
            OR a.effective_due_at IS DISTINCT FROM latest.effective_due_at
            OR a.expires_at IS DISTINCT FROM latest.expires_at))
        OR (latest.status = 'in_progress' AND latest.current_position IS NOT NULL AND NOT EXISTS (
            SELECT FROM test_assignment_answers WHERE attempt_id = latest.id
                AND position = latest.current_position AND section_id = latest.current_section_id))
        OR (latest.status = 'cancelled' AND a.status <> 'cancelled')
        OR (latest.status = 'completed' AND a.status = 'in_progress'
            AND (latest.data ? 'legacy' OR a.expires_at IS NOT NULL OR a.next_attempt_at < latest.finished_at))
        OR (a.finished_at < latest.finished_at)
        OR (a.status = 'in_progress' AND a.credited_attempt_id IS NULL
            AND (latest.attempt_number > 1 OR latest.status = 'completed'))
    THEN RAISE EXCEPTION 'Состояние назначения не соответствует попыткам' USING ERRCODE = '23514'; END IF;

    IF a.credited_attempt_id IS NOT NULL THEN
        SELECT * INTO credit FROM test_assignment_attempts
        WHERE assignment_id = aid AND id = a.credited_attempt_id AND status = 'completed';
        IF NOT FOUND OR (a.status = 'completed' AND
            (a.score, a.max_score, a.score_percent, a.is_passed, a.grade, a.finish_reason) IS DISTINCT FROM
            (credit.score, credit.max_score, credit.score_percent, credit.is_passed, credit.grade, credit.finish_reason))
        THEN RAISE EXCEPTION 'Неверная засчитываемая попытка или итог назначения' USING ERRCODE = '23514'; END IF;
    END IF;
    RETURN NULL;
END;
$$;

DROP TRIGGER check_attempt ON test_assignment_attempts;
CREATE CONSTRAINT TRIGGER check_attempt AFTER INSERT OR UPDATE OF status, current_section_id, current_position,
    effective_due_at, expires_at ON test_assignment_attempts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_assignment_attempts();
