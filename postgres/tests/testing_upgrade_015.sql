-- После testing_upgrade_013.sql, testing_upgrade_014.sql и соответствующих
-- миграций. В Go к этим данным добавлены прохождения через движок и Portal.
-- Снимки для проверки отката и перехода живут до закрытия соединения.
SET LOCAL plpgsql.check_asserts = on;
SET LOCAL TIME ZONE 'UTC';

DO $$
BEGIN
    ASSERT to_regclass('public.test_assignment_operations') IS NOT NULL
        AND EXISTS (SELECT FROM pg_attribute WHERE attrelid = 'test_assignment_attempts'::regclass
            AND attname = 'effective_due_at' AND NOT attisdropped),
        'Для исходных данных требуется схема 014';
    ASSERT (SELECT count(*) = 8
        AND count(*) FILTER (WHERE status = 'assigned' AND due_at > now()) = 1
        AND count(*) FILTER (WHERE status = 'expired') = 1
        AND count(*) FILTER (WHERE status = 'cancelled') = 2
        AND count(*) FILTER (WHERE status = 'in_progress' AND active_attempt_id IS NOT NULL
            AND next_timeout_at < effective_due_at) = 1
        AND count(*) FILTER (WHERE status = 'completed' AND credited_attempt_number = 1) = 3
        AND count(*) FILTER (WHERE is_invalidated AND invalidated_by IS NOT NULL
            AND invalidation_reason = 'Ошибка назначения' AND score = 1.25 AND revision = 4) = 1
        AND count(*) FILTER (WHERE started_at IS NOT NULL AND collaborator_fullname = 'Петрова'
            AND position_name = 'Инженер' AND subdivision_name = 'Отдел' AND org_name = 'Филиал') = 5
        FROM v_test_assignments WHERE source_type = 'course'),
        'Изменились статусы, аннулирование или кадровые снимки назначений 012';
    ASSERT (SELECT count(*) = 2
        AND count(*) FILTER (WHERE assignment_key = 'current' AND is_current AND is_passed AND score = 3.75) = 1
        AND count(*) FILTER (WHERE assignment_key = 'outdated' AND NOT is_current AND valid_until <= now()
            AND NOT is_passed AND score = 0) = 1
        FROM v_test_results WHERE source_type = 'course'),
        'Ожидались действующий и просроченный результаты без аннулированного';
    ASSERT (SELECT count(*) = 5 AND count(*) FILTER (WHERE p.id = a.credited_attempt_id) = 3
        AND bool_and(p.issued_count = 3 AND p.revision = 1 AND p.effective_due_at IS NOT DISTINCT FROM a.effective_due_at)
        FROM test_assignment_attempts p JOIN test_assignments a ON a.id = p.assignment_id
        WHERE a.source_type = 'course' AND p.data = '{"schema_version":1,"legacy":true}'),
        'Изменились перенесённые попытки или их документы';
    ASSERT (SELECT count(*) = 15 AND count(e.id) = 6 AND count(e.answered_at) = 5
        FROM test_assignment_answers b JOIN test_assignments a ON a.id = b.assignment_id
        LEFT JOIN test_answer_attempts e ON e.assignment_answer_id = b.id AND e.event_type = 'legacy'
        WHERE a.source_type = 'course'), 'Неверный состав выдачи и истории ответов 012';
END;
$$;

-- Отмена старой выдачи уже на схеме 014. Даже при прогоне только через
-- psql журнал содержит автора, причину, отпечаток и принятую редакцию.
WITH cancelled AS (
    UPDATE test_assignments SET status = 'cancelled', finish_reason = 'cancelled', finished_at = now()
    WHERE assignment_key = 'manual_known' AND status = 'assigned'
    RETURNING id, revision, assigned_by, available_from, due_at, time_limit_seconds
)
INSERT INTO test_assignment_operations(action, actor_account_id, actor_login, idempotency_key,
    request_hash, assignment_id, accepted_revision, created_count, data)
SELECT 'cancel', u.id, u.login, gen_random_uuid(), sha256('cancel manual_known'), a.id, a.revision, 0,
    jsonb_build_object('schema_version', 1, 'reason', 'Отмена до открытия',
        'before', jsonb_build_object('available_from', a.available_from, 'due_at', a.due_at,
            'time_limit_seconds', a.time_limit_seconds))
FROM cancelled a JOIN accounts u ON u.id = a.assigned_by;

DO $$
BEGIN
    ASSERT (SELECT count(*) = 1 FROM test_assignment_operations o JOIN test_assignments a ON a.id = o.assignment_id
        WHERE a.assignment_key = 'manual_known' AND a.status = 'cancelled' AND a.creation_operation_id IS NULL
            AND o.action = 'cancel' AND o.actor_login = 'examiner' AND o.accepted_revision = a.revision
            AND o.data->>'reason' = 'Отмена до открытия'), 'Не записана отмена старого назначения';
END;
$$;

-- Копируем строки целиком, включая JSONB, кадровые снимки, редакции, сроки,
-- ссылки, отпечатки команд и операций. Копии не зависят от исходных объектов.
CREATE TEMP TABLE relations_015 (relation name PRIMARY KEY);
INSERT INTO relations_015 VALUES
    ('test_versions'), ('test_assignments'), ('test_assignment_attempts'),
    ('test_assignment_answers'), ('test_answer_attempts'), ('test_assignment_commands'),
    ('test_assignment_operations'), ('v_test_assignments'), ('v_test_assignment_attempts'),
    ('v_test_results'), ('v_test_question_statistics');

DO $$
DECLARE
    rel name;
BEGIN
    FOR rel IN SELECT relation FROM relations_015 LOOP
        EXECUTE format('CREATE TEMP TABLE %I AS TABLE public.%I', 'before_015_' || rel, rel);
    END LOOP;
END;
$$;

CREATE FUNCTION pg_temp.check_upgrade_015() RETURNS void LANGUAGE plpgsql SET plpgsql.check_asserts = on AS $$
DECLARE
    rel name;
    unchanged boolean;
BEGIN
    FOR rel IN SELECT relation FROM relations_015 ORDER BY relation LOOP
        EXECUTE format('SELECT NOT EXISTS (
            (TABLE pg_temp.%1$I EXCEPT ALL TABLE public.%2$I)
            UNION ALL
            (TABLE public.%2$I EXCEPT ALL TABLE pg_temp.%1$I)
        )', 'before_015_' || rel, rel) INTO unchanged;
        ASSERT unchanged, 'Изменились данные ' || rel;
    END LOOP;
END;
$$;
