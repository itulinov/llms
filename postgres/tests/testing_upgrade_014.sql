-- Выполнять в транзакции после testing_upgrade_013.sql и миграции 013.
-- В Go к перенесённым строкам добавляется серия попыток по публикации 3/3.
-- Сохранить соединение до вызова pg_temp.check_migrated_014() после перехода.
SET LOCAL plpgsql.check_asserts = on;
SET LOCAL TIME ZONE 'UTC';

DO $$
BEGIN
    ASSERT to_regclass('test_assignment_attempts') IS NOT NULL
        AND to_regclass('test_assignment_operations') IS NULL
        AND NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid = 'test_assignment_attempts'::regclass
            AND attname = 'effective_due_at'), 'Для исходных данных требуется схема 013';
END;
$$;

-- Несколько незавершённых назначений одной пары законны до перехода.
-- У ручного назначения автор мог быть неизвестен даже при наличии аккаунта.
INSERT INTO test_assignments(test_id, test_version_id, collaborator_id, assignment_key,
    source_type, creation_method, assigned_by, available_from, due_at)
SELECT a.test_id, a.test_version_id, a.collaborator_id, key, source, source,
    CASE WHEN key = 'manual_known' THEN a.assigned_by END, opening, deadline
FROM test_assignments a CROSS JOIN (VALUES
    ('manual_known', 'manual', now() + interval '1 day', now() + interval '2 days'),
    ('manual_unknown', 'manual', NULL, NULL),
    ('self', 'self', NULL, NULL),
    ('api', 'api', NULL, now() + interval '1 day')
) AS cases(key, source, opening, deadline)
WHERE a.assignment_key = 'assigned';

DO $$
DECLARE
    original test_assignments;
BEGIN
    SELECT * INTO STRICT original FROM test_assignments WHERE assignment_key = 'assigned';
    ASSERT (SELECT count(*) = 12
        AND count(*) FILTER (WHERE status = 'assigned') = 5
        AND count(*) FILTER (WHERE status = 'in_progress' AND effective_due_at = due_at
            AND next_timeout_at < expires_at AND revision = 3) = 1
        AND count(*) FILTER (WHERE status = 'completed') = 3
        AND count(*) FILTER (WHERE status = 'expired') = 1
        AND count(*) FILTER (WHERE status = 'cancelled') = 2
        AND count(*) FILTER (WHERE source_type = 'course' AND creation_method = 'automatic'
            AND source_id IS NOT NULL AND source_item_id IS NOT NULL AND assigned_by IS NOT NULL) = 8
        AND count(*) FILTER (WHERE source_type = 'manual' AND assigned_by IS NOT NULL AND available_from > now()) = 1
        AND count(*) FILTER (WHERE source_type = 'manual' AND assigned_by IS NULL) = 1
        AND count(*) FILTER (WHERE source_type = 'self' AND assigned_by IS NULL) = 1
        AND count(*) FILTER (WHERE source_type = 'api' AND assigned_by IS NULL) = 1
        FROM test_assignments WHERE (collaborator_id, test_id) = (original.collaborator_id, original.test_id)),
        'Неполный набор статусов, источников или повторяющихся назначений 013';
    ASSERT (SELECT count(*) FILTER (WHERE started_at IS NULL AND collaborator_fullname = 'Орлова'
            AND position_name = 'Мастер' AND subdivision_name = 'Цех' AND org_name = 'Завод') = 7
        AND count(*) FILTER (WHERE started_at IS NOT NULL AND collaborator_fullname = 'Петрова'
            AND position_name = 'Инженер' AND subdivision_name = 'Отдел' AND org_name = 'Филиал') = 5
        AND count(*) FILTER (WHERE is_invalidated AND score = 1.25 AND revision = 4) = 1
        FROM v_test_assignments WHERE test_version_id = original.test_version_id),
        'Потерян кадровый снимок или аннулированный результат';
    ASSERT (SELECT count(*) = 5 AND count(*) FILTER (WHERE p.status = 'in_progress') = 1
        AND count(*) FILTER (WHERE p.id = a.credited_attempt_id) = 3
        AND bool_and(p.issued_count = 3 AND p.attempt_number = 1 AND p.revision = 1)
        FROM test_assignment_attempts p JOIN test_assignments a ON a.id = p.assignment_id
        WHERE p.data @> '{"legacy":true}'), 'Неверный состав перенесённых попыток';
    ASSERT (SELECT count(*) = 6 AND count(e.answered_at) = 5
            AND bool_and(e.answer IS NOT DISTINCT FROM b.answer)
        FROM test_answer_attempts e JOIN test_assignment_answers b ON b.id = e.assignment_answer_id
        WHERE e.event_type = 'legacy'), 'Потеряна история ответов 012';
    ASSERT (SELECT count(*) = 2
        AND count(*) FILTER (WHERE is_current AND score = 3.75 AND is_passed AND duration_seconds = 35) = 1
        AND count(*) FILTER (WHERE NOT is_current AND score = 0 AND NOT is_passed AND duration_seconds = 300) = 1
        FROM v_test_results WHERE test_version_id = original.test_version_id),
        'Изменились результаты до перехода с 013';
END;
$$;

-- Независимые копии без зависимостей от представлений. Сохраняем все
-- колонки, включая редакции, updated_at, JSONB, сроки и отпечатки команд.
CREATE TEMP TABLE relations_014 (relation name PRIMARY KEY);
INSERT INTO relations_014 VALUES
    ('test_versions'), ('test_assignments'), ('test_assignment_attempts'),
    ('test_assignment_answers'), ('test_answer_attempts'), ('test_assignment_commands'),
    ('v_test_assignments'), ('v_test_assignment_attempts'), ('v_test_results'),
    ('v_test_question_statistics');

DO $$
DECLARE
    rel name;
BEGIN
    FOR rel IN SELECT relation FROM relations_014 LOOP
        EXECUTE format('CREATE TEMP TABLE %I AS TABLE public.%I', 'before_014_' || rel, rel);
    END LOOP;
END;
$$;

-- Разрешаем новые колонки в конце. Сверяем прежние имена, порядок и типы
-- даже для пустой таблицы и проверяем строки в обе стороны с повторами.
CREATE FUNCTION pg_temp.check_upgrade_014() RETURNS void LANGUAGE plpgsql SET plpgsql.check_asserts = on AS $$
DECLARE
    rel name;
    saved regclass;
    columns_sql text;
    unchanged boolean;
BEGIN
    FOR rel IN SELECT relation FROM relations_014 ORDER BY relation LOOP
        saved := ('pg_temp.before_014_' || rel)::regclass;
        SELECT string_agg(quote_ident(b.attname), ', ' ORDER BY b.attnum),
            bool_and((b.attname, b.atttypid, b.atttypmod) IS NOT DISTINCT FROM
                     (a.attname, a.atttypid, a.atttypmod))
        INTO columns_sql, unchanged
        FROM pg_attribute b LEFT JOIN pg_attribute a
            ON a.attrelid = ('public.' || rel)::regclass AND a.attnum = b.attnum AND NOT a.attisdropped
        WHERE b.attrelid = saved AND b.attnum > 0 AND NOT b.attisdropped;
        ASSERT unchanged, 'Изменились прежние колонки ' || rel;

        EXECUTE format('WITH actual AS (SELECT %1$s FROM public.%2$I)
            SELECT NOT EXISTS (
                (TABLE %3$s EXCEPT ALL TABLE actual)
                UNION ALL
                (TABLE actual EXCEPT ALL TABLE %3$s)
            )', columns_sql, rel, saved) INTO unchanged;
        ASSERT unchanged, 'Изменились данные ' || rel;
    END LOOP;
END;
$$;

-- Вызывается также после COMMIT в Go, где есть несколько попыток, в том
-- числе у назначения с due_at IS NULL и сроком из настроек публикации.
CREATE FUNCTION pg_temp.check_migrated_014() RETURNS void LANGUAGE plpgsql SET plpgsql.check_asserts = on AS $$
BEGIN
    PERFORM pg_temp.check_upgrade_014();
    ASSERT NOT EXISTS (SELECT FROM test_assignment_operations)
        AND NOT EXISTS (SELECT FROM test_assignments
            WHERE creation_operation_id IS NOT NULL OR previous_assignment_id IS NOT NULL),
        'Переход приписал старым назначениям операции или связи';
    ASSERT NOT EXISTS (
        SELECT FROM test_assignment_attempts p JOIN before_014_test_assignments a ON a.id = p.assignment_id
        WHERE p.effective_due_at IS DISTINCT FROM a.effective_due_at
    ), 'Не перенесён фактический срок попытки';
    ASSERT (SELECT count(*) = 3 AND bool_and(tgenabled = 'O') FROM pg_trigger
        WHERE tgrelid = 'test_assignment_attempts'::regclass
            AND tgname IN ('guard_attempt','bump_revision','set_updated_at')),
        'Не восстановлена защита попыток';
END;
$$;
