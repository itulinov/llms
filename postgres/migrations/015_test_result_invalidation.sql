-- Применять одной транзакцией. Блокируем таблицы в порядке записи.
LOCK TABLE test_assignments, test_assignment_operations IN ACCESS EXCLUSIVE MODE;

ALTER TABLE test_assignment_operations
    DROP CONSTRAINT test_assignment_operations_action_check,
    ADD CONSTRAINT test_assignment_operations_action_check CHECK (
        action IN ('create','bulk_create','reassign','self_assign','update','extend','cancel','invalidate')),
    DROP CONSTRAINT assignment_cancel_reason,
    ADD CONSTRAINT assignment_operation_reason CHECK (action NOT IN ('cancel','invalidate')
        OR (jsonb_typeof(data->'reason') = 'string' AND data->>'reason' ~ '[^[:space:]]') IS TRUE);
COMMENT ON COLUMN test_assignment_operations.data IS 'Подтверждение операции и параметры до и после изменения. Для отмены и аннулирования обязателен reason.';
CREATE UNIQUE INDEX ix_test_operations_invalidate ON test_assignment_operations(assignment_id)
    WHERE action = 'invalidate';

-- Дата в истории совпадает с моментом аннулирования. Логин проверяем
-- только при записи, в журнале остаётся его снимок на момент операции.
CREATE FUNCTION guard_invalidation_operation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    SELECT a.invalidated_at INTO NEW.created_at
    FROM test_assignments a JOIN accounts u ON u.id = a.invalidated_by
    WHERE a.id = NEW.assignment_id AND a.status = 'completed' AND a.invalidated_at IS NOT NULL
        AND a.invalidated_by = NEW.actor_account_id AND u.login = NEW.actor_login
        AND a.revision = NEW.accepted_revision AND a.invalidation_reason = NEW.data->>'reason';
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Операция не соответствует аннулированию результата' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER guard_invalidation BEFORE INSERT ON test_assignment_operations
    FOR EACH ROW WHEN (NEW.action = 'invalidate') EXECUTE FUNCTION guard_invalidation_operation();

-- Назначение меняется первым, подтверждение с новой редакцией пишется
-- до COMMIT. Аннулирования до 015 остаются без записи в журнале.
CREATE FUNCTION check_invalidation_operation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM test_assignment_operations
        WHERE assignment_id = NEW.id AND action = 'invalidate') THEN
        RAISE EXCEPTION 'Нет подтверждения аннулирования результата'
            USING ERRCODE = '23514', CONSTRAINT = 'check_invalidation';
    END IF;
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER check_invalidation AFTER UPDATE OF invalidated_at ON test_assignments
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.invalidated_at IS NOT NULL)
    EXECUTE FUNCTION check_invalidation_operation();
