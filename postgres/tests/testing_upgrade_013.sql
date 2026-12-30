-- Исходные данные для перехода 012 → 013. Выполнять на пустой схеме 012.
-- Для отрицательных сценариев задайте SET LOCAL lms.fixture_013 перед загрузкой.
SET LOCAL plpgsql.check_asserts = on;
SET LOCAL TIME ZONE 'UTC';
SET LOCAL lms.actor_login = 'examiner';

DO $$
BEGIN
    ASSERT EXISTS (SELECT FROM information_schema.columns WHERE table_schema = 'public'
        AND table_name = 'test_questions' AND column_name = 'max_answer_attempts')
        AND to_regclass('test_assignment_attempts') IS NULL, 'Для исходных данных требуется схема 012';
    ASSERT NOT EXISTS (SELECT FROM collaborators) AND NOT EXISTS (SELECT FROM orgs)
        AND NOT EXISTS (SELECT FROM questions) AND NOT EXISTS (SELECT FROM tests),
        'Для сценария перехода нужна пустая тестовая БД';
END;
$$;

INSERT INTO accounts(login, password_hash, role) VALUES ('examiner', 'hash', 'admin');
INSERT INTO collaborators(lastname) VALUES ('Петрова');
INSERT INTO orgs(name) VALUES ('Филиал');
INSERT INTO subdivisions(name, org_id) SELECT 'Отдел', id FROM orgs;
INSERT INTO positions(name, subdivision_id, collaborator_id)
SELECT 'Инженер', s.id, c.id FROM subdivisions s CROSS JOIN collaborators c;

-- Полный снимок 1/1. У третьего вопроса порядок ответов фиксирован.
-- В сценарии fixed_order запрещаем перемешивание и у второго вопроса.
INSERT INTO tests(name, status, passing_percent, time_limit_seconds, result_validity_days, data)
VALUES ('Аттестация', 'active', 75, 900, 30, '{
    "schema_version":1, "description":"", "instructions":"", "completion_message":"",
    "navigation":{"mode":"sequential","allow_back":true,"allow_skip":true},
    "display":{"show_section_name":true,"show_question_number":true,"show_progress":true,"show_timer":true},
    "results":{"show_result":true,"show_points":true,"show_percent":true,"show_grade":true,
               "show_correct_answers":false,"show_feedback":false},
    "deadline_policy":"hard", "require_all_sections":false,
    "grading_scale":{"enabled":true,"boundaries":[{"percent":0,"grade":"Повторить"},{"percent":75,"grade":"Зачёт"}]}
}');
INSERT INTO test_sections(test_id, name, sort_order, time_limit_seconds, data)
SELECT id, 'Основной', 1, 300, '{"schema_version":1,"instructions":"",
    "navigation":{"mode":null,"allow_back":null,"allow_skip":null}}' FROM tests;
UPDATE test_sections SET data = jsonb_set(data, '{navigation}',
    '{"mode":null,"allow_back":false,"allow_skip":false}')
WHERE current_setting('lms.fixture_013', true) = 'no_skip';

INSERT INTO questions(code, title, status, content, default_points, data)
SELECT n, 'Вопрос ' || n, 'active', 'Сколько будет ' || n || ' + 1?', points,
    jsonb_build_object('schema_version', 1, 'settings', jsonb_build_object('shuffle_answers',
        n <> 3 AND (n <> 2 OR current_setting('lms.fixture_013', true) IS DISTINCT FROM 'fixed_order')),
        'grading', '{}'::jsonb, 'feedback', '{"correct":"","incorrect":""}'::jsonb, 'comment', '',
        'answers', jsonb_build_array(
            jsonb_build_object('id', gen_random_uuid(), 'text', (n+1)::text, 'is_correct', true),
            jsonb_build_object('id', gen_random_uuid(), 'text', n::text, 'is_correct', false)))
FROM (VALUES (1, 1.25), (2, 2.50), (3, 1.25)) AS bank(n, points);
UPDATE questions SET type = 'numerical_fill_in_blank',
    data = data || jsonb_build_object('settings', '{}'::jsonb,
        'answers', jsonb_build_array(jsonb_build_object('id', gen_random_uuid(), 'value', 2, 'tolerance', 0)))
WHERE code = '1' AND current_setting('lms.fixture_013', true) = 'numeric_scale';
INSERT INTO test_questions(test_id, section_id, question_id, sort_order)
SELECT s.test_id, s.id, q.id, q.code::int FROM test_sections s CROSS JOIN questions q;

WITH items AS (
    SELECT i.section_id, jsonb_agg(
        (to_jsonb(i) - ARRAY['test_id','section_id','max_answer_attempts']) ||
        jsonb_build_object('question_revision', q.revision, 'effective_points', q.default_points,
            'points_source', 'question',
            'question', to_jsonb(q) - ARRAY['created_at','updated_at','created_by','updated_by'])
        ORDER BY i.sort_order) AS list
    FROM test_questions i JOIN questions q ON q.id = i.question_id
    GROUP BY i.section_id
)
INSERT INTO test_versions(test_id, version, source_revision, published_at, published_by, published_by_login, data)
SELECT t.id, 1, t.revision, now() - interval '60 days', a.id, a.login, jsonb_build_object(
    'schema_version', 1, 'grading_engine_version', 1,
    'test', to_jsonb(t) - ARRAY['created_at','updated_at','created_by','updated_by','passing_points'],
    'sections', jsonb_build_array((to_jsonb(s) - ARRAY['test_id','passing_points']) ||
        jsonb_build_object('items', items.list)))
FROM tests t JOIN test_sections s ON s.test_id = t.id
JOIN items ON items.section_id = s.id CROSS JOIN accounts a;

-- Время относительно начала транзакции. Даже на границе суток один результат
-- действует, второй утратил актуальность, а у активного ещё не истекли таймеры.
WITH cases(key, age) AS (VALUES
    ('assigned',         interval '0'),
    ('expired',          interval '3 days'),
    ('cancelled_before', interval '4 days'),
    ('cancelled_after',  interval '5 days'),
    ('active',           interval '20 seconds'),
    ('current',          interval '1 day'),
    ('outdated',         interval '40 days'),
    ('invalidated',      interval '2 days')
)
INSERT INTO test_assignments(test_id, test_version_id, collaborator_id, assignment_key,
    source_type, source_id, source_item_id, creation_method, assigned_by,
    assigned_at, created_at, updated_at, available_from, due_at, time_limit_seconds, data)
SELECT v.test_id, v.id, c.id, key, 'course', gen_random_uuid(), gen_random_uuid(), 'automatic', a.id,
    now() - age - interval '1 day', now() - age - interval '1 day', now() - age - interval '1 day',
    now() - age - interval '1 hour', now() - age + interval '1 hour', 600,
    jsonb_build_object('schema_version', 1, 'source', jsonb_build_object('key', key))
FROM cases CROSS JOIN test_versions v CROSS JOIN collaborators c CROSS JOIN accounts a;

UPDATE test_assignments SET status = 'expired', finish_reason = 'deadline', finished_at = due_at
WHERE assignment_key = 'expired';
UPDATE test_assignments SET status = 'cancelled', finish_reason = 'cancelled', finished_at = available_from
WHERE assignment_key = 'cancelled_before';
UPDATE test_assignments SET status = 'in_progress', started_at = assigned_at + interval '1 day'
WHERE status = 'assigned' AND assignment_key <> 'assigned';

-- Триггер уже зафиксировал кадровые сведения. Текущие карточки теперь отличаются.
UPDATE collaborators SET lastname = 'Орлова';
UPDATE positions SET name = 'Мастер';
UPDATE subdivisions SET name = 'Цех';
UPDATE orgs SET name = 'Завод';
UPDATE questions SET status = 'archive' WHERE code = '1';

-- Из старого документа известны позиция, сроки раздела и состояние вопросов.
-- Для 1/1 нет расходуемых попыток ответа и индивидуального таймера вопроса.
UPDATE test_assignments a SET
    expires_at = started_at + time_limit_seconds * interval '1 second',
    next_timeout_at = started_at + interval '300 seconds',
    last_activity_at = started_at + interval '20 seconds',
    data = a.data || jsonb_build_object(
        'current_position', 2, 'current_section_id', v.data #>> '{sections,0,id}',
        'section_started_at', started_at, 'section_deadline', started_at + interval '300 seconds')
FROM test_versions v WHERE a.test_version_id = v.id AND a.assignment_key = 'active';

-- Выдаём все три размещения из публикации, включая архивный вопрос.
CREATE TEMP TABLE items_012 AS
SELECT v.id AS version_id, (v.data #>> '{sections,0,id}')::uuid AS section_id,
    (item->>'id')::uuid AS item_id, (item->>'question_id')::uuid AS question_id,
    (item->>'question_revision')::bigint AS question_revision, pos, (item->>'effective_points')::numeric AS points,
    item #>> '{question,data,answers,0,id}' AS right_id,
    item #>> '{question,data,answers,1,id}' AS wrong_id
FROM test_versions v
CROSS JOIN jsonb_array_elements(v.data #> '{sections,0,items}') WITH ORDINALITY AS issued(item, pos);

-- У отменённого прохождения порядок неизвестен. Отрицательные сценарии
-- затрагивают текущий вопрос активного прохождения.
INSERT INTO test_assignment_answers(assignment_id, question_id, question_revision, section_id,
    item_id, position, max_score, data)
SELECT a.id, i.question_id, i.question_revision, i.section_id, i.item_id, i.pos, i.points,
    CASE WHEN i.wrong_id IS NULL OR a.assignment_key = 'cancelled_after' OR
        (current_setting('lms.fixture_013', true) = 'ambiguous' AND a.assignment_key = 'active' AND pos = 2)
        THEN '{"schema_version":1}'::jsonb
        WHEN pos = 3 THEN jsonb_build_object('schema_version', 1, 'option_ids', jsonb_build_array(i.right_id, i.wrong_id))
        ELSE jsonb_build_object('schema_version', 1, 'option_ids', jsonb_build_array(i.wrong_id, i.right_id))
    END || CASE WHEN current_setting('lms.fixture_013', true) = 'extra_field'
        AND a.assignment_key = 'active' AND pos = 2 THEN '{"unknown":1}'::jsonb ELSE '{}'::jsonb END
FROM test_assignments a JOIN items_012 i ON i.version_id = a.test_version_id
WHERE a.status = 'in_progress';

-- Редакцию увеличивают открытие и запись ответа или нулевого балла за пропуск.
-- В старой отменённой записи неизвестны время и оценка ответа.
UPDATE test_assignment_answers r SET started_at = a.started_at + (r.position - 1) * interval '10 seconds'
FROM test_assignments a WHERE r.assignment_id = a.id AND r.position <= CASE a.assignment_key
    WHEN 'current' THEN 3 WHEN 'outdated' THEN 1 ELSE 2 END;

WITH submitted(key, number, correct) AS (VALUES
    ('active',          1, true),
    ('cancelled_after', 1, NULL),
    ('current',         1, true),
    ('current',         2, true),
    ('outdated',        1, false),
    ('invalidated',     1, true)
)
UPDATE test_assignment_answers r SET
    answer = CASE WHEN i.wrong_id IS NULL THEN jsonb_build_object('schema_version', 1, 'value',
            CASE WHEN key = 'active' THEN 2.0000000 WHEN correct THEN 2 ELSE 1 END)
        ELSE jsonb_build_object('schema_version', 1, 'option_id',
            CASE WHEN key = 'active' THEN upper(i.right_id) WHEN correct THEN i.right_id ELSE i.wrong_id END) END,
    answered_at = CASE WHEN correct IS NOT NULL THEN r.started_at + interval '10 seconds' END,
    is_correct = correct,
    score = CASE correct WHEN true THEN r.max_score WHEN false THEN 0 END
FROM submitted JOIN test_assignments a ON a.assignment_key = key
JOIN items_012 i ON i.version_id = a.test_version_id AND i.pos = number
WHERE r.assignment_id = a.id AND r.item_id = i.item_id;

UPDATE test_assignments SET status = 'cancelled', finish_reason = 'cancelled',
    last_activity_at = started_at + interval '10 seconds', finished_at = started_at + interval '1 minute'
WHERE assignment_key = 'cancelled_after';

UPDATE test_assignment_answers r SET score = 0 FROM test_assignments a
WHERE r.assignment_id = a.id AND a.assignment_key IN ('current','outdated','invalidated') AND r.answer IS NULL;

WITH results(key, reason, duration, points, percent, passed) AS (VALUES
    ('current',     'submitted',  35, 3.75, 75, true),
    ('outdated',    'timeout',   300, 0.00,  0, false),
    ('invalidated', 'submitted',  20, 1.25, 25, false)
)
UPDATE test_assignments SET status = 'completed', finish_reason = reason,
    finished_at = started_at + duration * interval '1 second',
    last_activity_at = started_at + CASE WHEN reason = 'timeout' THEN interval '10 seconds'
                                         ELSE duration * interval '1 second' END,
    score = points, max_score = 5, score_percent = percent, is_passed = passed,
    grade = CASE WHEN passed THEN 'Зачёт' ELSE 'Повторить' END,
    valid_until = started_at + duration * interval '1 second' + interval '30 days'
FROM results WHERE assignment_key = key;

UPDATE test_assignments SET invalidated_at = finished_at + interval '1 hour',
    invalidated_by = (SELECT id FROM accounts), invalidation_reason = 'Ошибка назначения'
WHERE assignment_key = 'invalidated';

-- Независимые копии со всеми прежними колонками, включая JSONB, редакции,
-- снимки и даты. Они не создают зависимостей от заменяемых представлений.
CREATE TEMP TABLE before_013_versions AS TABLE test_versions;
CREATE TEMP TABLE before_013_assignments AS TABLE test_assignments;
CREATE TEMP TABLE before_013_answers AS TABLE test_assignment_answers;
CREATE TEMP TABLE before_013_list AS TABLE v_test_assignments;
CREATE TEMP TABLE before_013_results AS TABLE v_test_results;
CREATE TEMP TABLE before_013_statistics AS TABLE v_test_question_statistics;

CREATE FUNCTION pg_temp.check_fixtures_012(scenario text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    active before_013_assignments;
    snapshot jsonb;
BEGIN
    SELECT * INTO STRICT active FROM before_013_assignments WHERE status = 'in_progress';
    SELECT data INTO STRICT snapshot FROM before_013_versions WHERE id = active.test_version_id;

    ASSERT (SELECT count(*) = 8
        AND count(*) FILTER (WHERE status = 'assigned' AND due_at > now()) = 1
        AND count(*) FILTER (WHERE status = 'expired' AND due_at < now()) = 1
        AND count(*) FILTER (WHERE status = 'cancelled' AND started_at IS NULL) = 1
        AND count(*) FILTER (WHERE status = 'cancelled' AND started_at IS NOT NULL) = 1
        AND count(*) FILTER (WHERE status = 'completed') = 3
        AND count(*) FILTER (WHERE assignment_key = 'invalidated' AND invalidated_at > finished_at
            AND invalidated_by IS NOT NULL AND invalidation_reason = 'Ошибка назначения'
            AND score = 1.25 AND revision = 4) = 1
        FROM before_013_assignments), 'Неполный набор назначений 012';
    ASSERT (SELECT count(*) = 8
        AND count(*) FILTER (WHERE started_at IS NULL AND collaborator_fullname = 'Орлова'
            AND position_name = 'Мастер' AND subdivision_name = 'Цех' AND org_name = 'Завод') = 3
        AND count(*) FILTER (WHERE started_at IS NOT NULL AND collaborator_fullname = 'Петрова'
            AND position_name = 'Инженер' AND subdivision_name = 'Отдел' AND org_name = 'Филиал') = 5
        FROM before_013_list), 'Кадровый снимок должен отличаться от текущих данных';

    ASSERT (SELECT count(*) = 15 AND count(r.started_at) = 10 AND count(answer) = 6 AND count(answered_at) = 5
        AND count(*) FILTER (WHERE is_correct) = 4 AND count(*) FILTER (WHERE NOT is_correct) = 1
        AND count(*) FILTER (WHERE answer IS NOT NULL AND answered_at IS NULL
            AND r.score IS NULL AND is_correct IS NULL AND a.assignment_key = 'cancelled_after') = 1
        AND bool_and(r.revision = 1 + (r.started_at IS NOT NULL)::int
            + (r.answer IS NOT NULL OR r.score IS NOT NULL)::int)
        FROM before_013_answers r JOIN before_013_assignments a ON a.id = r.assignment_id),
        'Неверный набор открытых, пропущенных и отвеченных вопросов';
    ASSERT (SELECT count(*) = 2
        AND count(*) FILTER (WHERE assignment_key = 'current' AND is_current AND is_passed
            AND score = 3.75 AND score_percent = 75 AND duration_seconds = 35) = 1
        AND count(*) FILTER (WHERE assignment_key = 'outdated' AND NOT is_current AND NOT is_passed
            AND score = 0 AND duration_seconds = 300) = 1
        FROM before_013_results), 'Ожидались действующий и утративший актуальность результаты';
    -- Вопрос 1 получил два ответа, вопрос 2 — один, вопрос 3 открывали без ответа.
    ASSERT (SELECT count(*) = 3 FROM before_013_statistics), 'Ожидалась одна строка на вопрос';
    ASSERT (SELECT count(*) = 3 FROM before_013_statistics s
        JOIN items_012 i USING (question_id, question_revision)
        JOIN (VALUES
            (1, 2, 2, 0, 0, 0, 1, 50,  50),
            (2, 1, 1, 1, 0, 1, 1, 50, 100),
            (3, 1, 0, 2, 1, 1, 0,  0, NULL)
        ) AS expected(pos, opened, answered, skipped, opened_skipped, unopened, correct, pct, pct_answered)
        USING (pos)
        WHERE issued_count = 2 AND opened_count = opened AND answered_count = answered
          AND skipped_count = skipped AND opened_skipped_count = opened_skipped AND not_opened_count = unopened
          AND correct_count = correct AND correct_percent_total = pct
          AND correct_percent_answered IS NOT DISTINCT FROM pct_answered),
        'Статистика должна учитывать только два неаннулированных результата';

    ASSERT active.assignment_key = 'active' AND active.revision = 3
        AND active.data->>'current_position' = '2'
        AND active.data->>'current_section_id' = snapshot #>> '{sections,0,id}'
        AND (active.data->>'section_started_at')::timestamptz = active.started_at
        AND (active.data->>'section_deadline')::timestamptz = active.next_timeout_at
        AND active.last_activity_at <= now() AND now() < active.next_timeout_at
        AND active.next_timeout_at = active.started_at + interval '300 seconds'
        AND active.expires_at = active.started_at + interval '600 seconds',
        'Позиция и таймеры начатого прохождения не согласованы';
    ASSERT (SELECT count(*) = 3 FROM before_013_answers r
        JOIN jsonb_array_elements(snapshot #> '{sections,0,items}') WITH ORDINALITY AS issued(item, pos)
            ON pos = r.position
        WHERE r.assignment_id = active.id AND r.section_id = (active.data->>'current_section_id')::uuid
          AND r.question_id = (item->>'question_id')::uuid AND r.question_revision = (item->>'question_revision')::bigint
          AND r.item_id = (item->>'id')::uuid AND r.max_score = (item->>'effective_points')::numeric
          AND (r.started_at IS NOT NULL) = (pos <= 2)
          AND CASE WHEN scenario = 'numeric_scale' AND pos = 1 THEN r.answer->>'value' = '2.0000000'
              AND r.is_correct AND r.score = r.max_score AND NOT r.data ? 'option_ids'
              WHEN pos = 1 THEN lower(r.answer->>'option_id') = item #>> '{question,data,answers,0,id}'
              AND r.is_correct AND r.score = r.max_score AND r.answered_at <= active.last_activity_at
              ELSE r.answer IS NULL END
          AND coalesce((item #>> '{question,data,settings,shuffle_answers}')::boolean, false) =
              (pos <> 3 AND (scenario <> 'fixed_order' OR pos <> 2) AND (scenario <> 'numeric_scale' OR pos <> 1))
          AND (r.data ? 'unknown') = (scenario = 'extra_field' AND pos = 2)
          AND CASE WHEN scenario = 'ambiguous' AND pos = 2 OR scenario = 'numeric_scale' AND pos = 1 THEN NOT r.data ? 'option_ids'
              WHEN pos = 3 THEN r.data->'option_ids' = jsonb_build_array(
                  item #>> '{question,data,answers,0,id}', item #>> '{question,data,answers,1,id}')
              ELSE r.data->'option_ids' = jsonb_build_array(
                  item #>> '{question,data,answers,1,id}', item #>> '{question,data,answers,0,id}') END),
        'Вариант или признак неоднозначности не соответствует сценарию';
END;
$$;

SELECT pg_temp.check_fixtures_012(coalesce(current_setting('lms.fixture_013', true), ''));

-- Проверяем все прежние колонки в обе стороны. Состав старой строки берём
-- из копии 012, чтобы добавление колонок не скрывало потерь и дубликатов.
CREATE FUNCTION pg_temp.check_upgrade_013() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    name text;
    unchanged boolean;
    active test_assignments;
    p record;
BEGIN
    FOR name IN SELECT unnest(ARRAY['versions','assignments','answers','list','results','statistics']) LOOP
        EXECUTE format('
            WITH actual AS (
                SELECT (jsonb_populate_record(NULL::before_013_%1$s, to_jsonb(r))).* FROM %2$I r
            )
            SELECT NOT EXISTS (
                (TABLE before_013_%1$s EXCEPT ALL TABLE actual)
                UNION ALL
                (TABLE actual EXCEPT ALL TABLE before_013_%1$s)
            )', name, CASE name
                WHEN 'versions' THEN 'test_versions'
                WHEN 'assignments' THEN 'test_assignments'
                WHEN 'answers' THEN 'test_assignment_answers'
                WHEN 'list' THEN 'v_test_assignments'
                WHEN 'results' THEN 'v_test_results'
                WHEN 'statistics' THEN 'v_test_question_statistics' END)
        INTO unchanged;
        ASSERT unchanged, 'Изменились прежние данные или типы полей ' || name;
    END LOOP;
    ASSERT (SELECT count(*)=5 AND bool_and(attempt_number=1 AND issued_count=3
        AND data='{"schema_version":1,"legacy":true}') FROM test_assignment_attempts);
    ASSERT (SELECT count(*)=8 FROM v_test_assignments);
    ASSERT (SELECT count(*)=3 AND bool_and(attempts_started=0 AND credited_attempt_id IS NULL
        AND active_attempt_id IS NULL) FROM v_test_assignments WHERE started_at IS NULL);
    ASSERT (SELECT count(*)=5 AND bool_and(a.attempts_started=1 AND a.status=h.status
        AND (a.started_at,a.finished_at,a.expires_at,a.last_activity_at,a.finish_reason,a.score,a.max_score,
             a.score_percent,a.is_passed,a.grade) IS NOT DISTINCT FROM
            (h.started_at,h.finished_at,h.expires_at,h.last_activity_at,h.finish_reason,h.score,h.max_score,
             h.score_percent,h.is_passed,h.grade)
        AND h.is_credited=(a.status='completed')
        AND (a.credited_attempt_id IS NOT DISTINCT FROM h.id) = h.is_credited
        AND (a.active_attempt_id IS NOT DISTINCT FROM h.id) = (a.status='in_progress'))
        FROM v_test_assignments a JOIN v_test_assignment_attempts h ON h.assignment_id=a.id);
    ASSERT (SELECT count(*)=15 AND bool_and(r.position=r.section_position AND r.max_answer_attempts=1
        AND r.attempts_used=0 AND NOT r.answer_locked AND NOT r.time_expired AND r.question_deadline IS NULL)
        FROM test_assignment_answers r JOIN test_assignment_attempts h
            ON h.id=r.attempt_id AND h.assignment_id=r.assignment_id);
    ASSERT (SELECT count(*)=6 FROM test_answer_attempts);
    ASSERT (SELECT count(*)=6 AND bool_and(e.event_type='legacy' AND e.sequence_number=1 AND e.attempt_number IS NULL
        AND (e.answer,e.score,e.is_correct,e.answered_at) IS NOT DISTINCT FROM
            (r.answer,r.score,r.is_correct,r.answered_at))
        FROM test_answer_attempts e JOIN before_013_answers r ON r.id=e.assignment_answer_id);
    ASSERT NOT EXISTS (SELECT FROM test_assignment_commands);

    SELECT * INTO STRICT active FROM test_assignments WHERE status='in_progress';
    SELECT * INTO STRICT p FROM test_assignment_attempts WHERE assignment_id=active.id;
    ASSERT active.effective_due_at=active.due_at AND p.current_position=2
        AND p.current_section_id=(active.data->>'current_section_id')::uuid
        AND p.section_started_at=active.started_at AND p.section_deadline=active.next_timeout_at;

    -- Активную старую попытку можно закончить, но нельзя получить вторую.
    UPDATE test_assignment_answers SET score=0 WHERE attempt_id=p.id AND answer IS NULL;
    UPDATE test_assignment_attempts SET status='completed',finished_at=now(),finish_reason='submitted',
        score=1.25,max_score=5,score_percent=25,is_passed=false,is_diagnostic=false WHERE id=p.id;
    BEGIN
        INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (active.id,2,now(),3);
        RAISE EXCEPTION 'Повторный запуск после перехода с 012';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    UPDATE test_assignments SET status='completed',credited_attempt_id=p.id,finished_at=now(),
        finish_reason='submitted',score=1.25,max_score=5,score_percent=25,is_passed=false WHERE id=active.id;
    -- Этот прогон завершается ROLLBACK. Подтверждение проверки движком
    -- перед COMMIT проверяется отдельно в TestPostgresSessions/Attempts/Upgrade013.
    SET CONSTRAINTS check_assignment, check_attempt, check_inserted_answer, check_changed_answer IMMEDIATE;
    ASSERT (SELECT count(*)=3 FROM v_test_results);
END;
$$;
