-- Проверки актуальной схемы и отдельный прогон before_012 для перехода 011 → 012.
-- Данные для перехода 012 → 013 готовит только testing_upgrade_013.sql.
SET LOCAL plpgsql.check_asserts = on;
SET LOCAL lms.actor_login = 'author';

DO $$
BEGIN
    ASSERT NOT EXISTS (SELECT FROM test_assignments)
       AND NOT EXISTS (SELECT FROM test_assignment_answers)
       AND NOT EXISTS (SELECT FROM test_versions),
        'После проверки перехода остались данные тестирования';
END;
$$;

CREATE FUNCTION pg_temp.reject(stmt text, expected text DEFAULT '23514') RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    BEGIN
        EXECUTE stmt;
    EXCEPTION WHEN OTHERS THEN
        IF SQLSTATE = expected THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Ожидался отказ % для %', expected, stmt;
END;
$$;

INSERT INTO accounts(login, password_hash, role) VALUES ('author','hash','admin');
INSERT INTO questions(title, type) SELECT kind, kind FROM unnest(ARRAY[
    'multiple_choice','multiple_response','gap_fill','numerical_fill_in_blank','match_item','order'
]) kind;
INSERT INTO tests(name, passing_percent) VALUES ('Экзамен',80), ('Другой',NULL);
INSERT INTO test_sections(test_id,name,sort_order) SELECT id,'Основной',1 FROM tests;
INSERT INTO test_sections(test_id,name,sort_order,selection_mode,selection_count)
SELECT id,'Дополнительный',2,'random',1 FROM tests WHERE name='Экзамен';

DO $$
DECLARE
    t uuid := (SELECT id FROM tests WHERE name='Экзамен');
    s uuid := (SELECT id FROM test_sections WHERE test_id=t AND sort_order=1);
    other_section uuid := (SELECT id FROM test_sections WHERE test_id<>t);
    q uuid := (SELECT id FROM questions WHERE type='order');
    actor uuid := (SELECT id FROM accounts);
    v uuid;
    rev bigint;
BEGIN
    ASSERT (SELECT count(*)=6 AND bool_and(status='draft' AND revision=1) FROM questions);
    ASSERT NOT EXISTS (SELECT FROM v_tests WHERE can_publish);
    PERFORM pg_temp.reject('UPDATE questions SET type=''unknown''');
    PERFORM pg_temp.reject('UPDATE questions SET default_points=0');
    PERFORM pg_temp.reject('UPDATE questions SET revision=0');
    PERFORM pg_temp.reject('UPDATE questions SET status=''active''');
    PERFORM pg_temp.reject('UPDATE tests SET status=''unknown''');
    PERFORM pg_temp.reject('UPDATE tests SET passing_percent=101');
    PERFORM pg_temp.reject('UPDATE tests SET time_limit_seconds=0');
    PERFORM pg_temp.reject('UPDATE test_sections SET selection_mode=''random'',selection_count=NULL');
    PERFORM pg_temp.reject('UPDATE questions SET data=''{}''');
    PERFORM pg_temp.reject('UPDATE questions SET data=''{"schema_version":"1"}''');
    PERFORM pg_temp.reject('UPDATE questions SET data=''{"schema_version":1.5}''');
    PERFORM pg_temp.reject('UPDATE questions SET data=''[]''');
    PERFORM pg_temp.reject(format('INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
        VALUES (%L,%L,%L,1)',t,other_section,q),'23503');

    UPDATE questions SET content=title, status='active',
        data='{"schema_version":1,"answers":[{},{}]}';
    SELECT revision INTO rev FROM tests WHERE id=t;
    SET LOCAL lms.actor_login='editor';
    INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
    SELECT t,s,id,row_number() OVER (ORDER BY title) FROM questions;
    ASSERT (SELECT revision>rev AND created_by='author' AND updated_by='editor' FROM tests WHERE id=t);
    ASSERT (SELECT bool_and(tests_count=1 AND answers_count=2) FROM v_questions);
    PERFORM pg_temp.reject(format('INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
        VALUES (%L,%L,%L,7)',t,s,q),'23505');
    PERFORM pg_temp.reject('UPDATE test_questions SET points=0');
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET sort_order=7-sort_order;
    UPDATE test_sections SET sort_order=3-sort_order WHERE test_id=t;
    UPDATE test_questions SET section_id=(SELECT id FROM test_sections WHERE test_id=t AND id<>s),
        is_required=true WHERE sort_order<=3;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET selection_count=4 WHERE selection_mode='random';
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET selection_count=3 WHERE selection_mode='random';
    ASSERT (SELECT can_publish AND sections_count=2 AND questions_count=6 AND selected_questions_count=6
        FROM v_tests WHERE id=t);

    INSERT INTO test_versions(test_id, version, source_revision, published_by, published_by_login, data)
    SELECT t,1,revision,actor,'author',jsonb_build_object('schema_version',1,'grading_engine_version',1,
        'test',jsonb_build_object('id',t,'name',name),'sections',(
            SELECT jsonb_agg(jsonb_build_object('id',b.id,'items',(
                SELECT jsonb_agg(jsonb_build_object('id',i.id,'question_id',i.question_id,
                    'question_revision',bank.revision) ORDER BY i.sort_order)
                FROM test_questions i JOIN questions bank ON bank.id=i.question_id WHERE i.section_id=b.id
            )) ORDER BY b.sort_order) FROM test_sections b WHERE b.test_id=t
        )) FROM tests WHERE id=t RETURNING id INTO v;
    ASSERT (SELECT NOT has_unpublished_changes AND NOT has_changed_questions FROM v_tests WHERE id=t);
    PERFORM pg_temp.reject('UPDATE test_versions SET version=2');
    PERFORM pg_temp.reject('DELETE FROM test_versions');
    UPDATE questions SET status='archive' WHERE id=q;
    ASSERT (SELECT has_archived_questions AND NOT can_publish AND changed_questions_count=1
        AND NOT has_unpublished_changes FROM v_tests WHERE id=t);
    UPDATE tests SET name='Новое название' WHERE id=t;
    INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data,restored_from_version_id)
    SELECT t,2,source_revision,actor,'author',data,v FROM test_versions WHERE id=v;
    ASSERT (SELECT published_version=2 AND has_unpublished_changes FROM v_tests WHERE id=t);
    PERFORM pg_temp.reject('UPDATE test_versions SET data=data');
    PERFORM pg_temp.reject('INSERT INTO test_versions(test_id,version,source_revision,published_by,
        published_by_login,data,restored_from_version_id) SELECT test_id,3,source_revision,published_by,
        published_by_login,data - ''sections'',id FROM test_versions WHERE version=1');
    PERFORM pg_temp.reject(format('INSERT INTO test_versions(test_id,version,source_revision,published_by,
        published_by_login,data,restored_from_version_id) SELECT %L,1,1,published_by,published_by_login,data,id
        FROM test_versions WHERE version=1',(SELECT id FROM tests WHERE id<>t)),'23503');
END;
$$;

INSERT INTO collaborators(lastname) VALUES ('Иванов');
INSERT INTO orgs(name) VALUES ('Филиал');
INSERT INTO subdivisions(name,org_id) SELECT 'Отдел',id FROM orgs;
INSERT INTO positions(name,subdivision_id,collaborator_id)
SELECT 'Специалист',s.id,c.id FROM subdivisions s CROSS JOIN collaborators c;

INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
SELECT test_id,v.id,c.id,'manual','manual',k
FROM test_versions v CROSS JOIN collaborators c CROSS JOIN unnest(ARRAY['a','b','c','d','e']) k
WHERE version=1;

DO $$
DECLARE
    actor uuid := (SELECT id FROM accounts);
    aid uuid := (SELECT id FROM test_assignments WHERE assignment_key='a');
BEGIN
    PERFORM pg_temp.reject('INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
        source_type,creation_method,assignment_key) SELECT test_id,test_version_id,collaborator_id,
        source_type,creation_method,assignment_key FROM test_assignments','23505');
    PERFORM pg_temp.reject('INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
        source_type,creation_method,assignment_key) SELECT (SELECT id FROM tests WHERE name=''Другой''),
        test_version_id,collaborator_id,source_type,creation_method,''other'' FROM test_assignments LIMIT 1','23503');
    PERFORM pg_temp.reject('UPDATE test_assignments SET available_from=now(),due_at=now()');
    PERFORM pg_temp.reject('UPDATE test_assignments SET test_version_id=(SELECT id FROM test_versions WHERE version=2)');
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''completed''');
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''in_progress''');
    PERFORM pg_temp.reject('DELETE FROM test_assignments');
    UPDATE test_assignments SET status='expired', finish_reason='deadline' WHERE assignment_key='b';
    UPDATE test_assignments SET status='cancelled', finish_reason='cancelled' WHERE assignment_key='c';
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''assigned'' WHERE status=''expired''');
    UPDATE test_assignments SET status='in_progress', started_at=now() WHERE status='assigned';
    UPDATE test_assignments SET status='cancelled', finish_reason='cancelled' WHERE assignment_key='d';
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''in_progress'',started_at=now() WHERE status=''cancelled''');
    PERFORM pg_temp.reject('UPDATE test_assignments SET started_at=now()+interval ''1 hour'' WHERE status=''in_progress''');
    UPDATE collaborators SET lastname='Сидоров';
    UPDATE subdivisions SET name='Другой отдел';
    ASSERT (SELECT collaborator_fullname='Иванов' AND subdivision_name='Отдел' AND position_name='Специалист'
        AND org_name='Филиал' AND test_name='Экзамен' FROM v_test_assignments WHERE id=aid);

    INSERT INTO test_assignment_answers(assignment_id,question_id,question_revision,section_id,item_id,position,max_score)
    SELECT a.id,i.question_id,2,i.section_id,i.id,row_number() OVER (PARTITION BY a.id ORDER BY i.id),1
    FROM test_assignments a JOIN test_questions i ON i.test_id=a.test_id WHERE a.status='in_progress';
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET question_id=gen_random_uuid()');
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET score=2');
    UPDATE test_assignment_answers SET started_at=now() WHERE position<=2;
    UPDATE test_assignment_answers SET answered_at=now(), answer='{"schema_version":1,"text":"Да"}'
        WHERE position=1 AND revision=2;
    UPDATE test_assignment_answers SET answer=NULL WHERE position=1 AND revision=2;
    ASSERT NOT FOUND;
    UPDATE test_assignment_answers SET score=CASE WHEN position=1 AND assignment_id=aid THEN 1 ELSE 0 END,
        is_correct=CASE WHEN answer IS NOT NULL THEN assignment_id=aid END;
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''completed'' WHERE status=''in_progress''');
    UPDATE test_assignments SET status='completed', finished_at=now(), finish_reason='submitted',
        score=CASE WHEN id=aid THEN 1 ELSE 0 END, max_score=6,
        score_percent=CASE WHEN id=aid THEN 16.67 ELSE 0 END, is_passed=(id=aid),
        valid_until=now() WHERE status='in_progress';
    ASSERT (SELECT count(*)=2 AND bool_and(NOT is_current) FROM v_test_results);
    ASSERT (SELECT sum(issued_count)=12 AND sum(opened_count)=4 AND sum(answered_count)=2
        AND sum(skipped_count)=10 AND sum(opened_skipped_count)=2 AND sum(not_opened_count)=8
        AND sum(correct_count)=1 AND max(correct_percent_answered)=50
        AND count(correct_percent_answered)=1 FROM v_test_question_statistics);
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET score=0');
    PERFORM pg_temp.reject('DELETE FROM test_assignment_answers');
    PERFORM pg_temp.reject('TRUNCATE test_assignment_answers');
    PERFORM pg_temp.reject('TRUNCATE test_versions CASCADE');
    PERFORM pg_temp.reject('UPDATE test_assignments SET score=0 WHERE status=''completed''');
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''in_progress'' WHERE status=''completed''');
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now(),invalidated_by=%L,
        invalidation_reason='' '' WHERE status=''completed''',actor));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now(),invalidated_by=%L,
        invalidation_reason=''Ошибка'',score=0 WHERE id=%L',actor,aid));
    UPDATE test_assignments SET invalidated_at=now(),invalidated_by=actor,invalidation_reason='Ошибка'
        WHERE status='completed';
    PERFORM pg_temp.reject('UPDATE test_assignments SET invalidation_reason=''Ещё раз'' WHERE status=''completed''');
    ASSERT NOT EXISTS (SELECT FROM v_test_results);
    ASSERT NOT EXISTS (SELECT FROM v_test_question_statistics);
    ASSERT (SELECT is_invalidated AND score=1 AND is_passed FROM v_test_assignments WHERE id=aid);
    ASSERT (SELECT count(*)=6 AND count(answer)=1 FROM test_assignment_answers WHERE assignment_id=aid);
END;
$$;

\if :{?before_012}
-- Один старый тест готов к публикации, у второго заполнен состав, но нет порога.
UPDATE questions SET status='active' WHERE status='archive';
INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
SELECT s.test_id,s.id,q.id,1 FROM test_sections s JOIN tests t ON t.id=s.test_id
CROSS JOIN questions q WHERE t.name='Другой' AND q.type='order';

-- В представлении SELECT * фиксирует состав колонок до ALTER TABLE.
-- Сравниваем все прежние поля, включая редакции, авторство и результаты.
CREATE TEMP VIEW legacy_data AS
SELECT
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM questions) r) AS questions,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM tests) r) AS tests,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM test_sections) r) AS sections,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM test_questions) r) AS items,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM test_versions) r) AS versions,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM test_assignments) r) AS assignments,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM test_assignment_answers) r) AS answers,
    (SELECT jsonb_agg(r ORDER BY id) FROM (SELECT * FROM v_tests) r) AS list;
CREATE TEMP TABLE before_012 AS TABLE legacy_data;

CREATE FUNCTION pg_temp.check_upgrade_012() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    ASSERT (SELECT old = current FROM before_012 old CROSS JOIN legacy_data current),
        'Миграция изменила данные или прежние показатели v_tests';
    ASSERT (SELECT count(*)=2 AND bool_and(can_publish=(passing_percent IS NOT NULL)) FROM v_tests);
    ASSERT NOT EXISTS (SELECT FROM tests WHERE passing_points IS NOT NULL);
    ASSERT NOT EXISTS (SELECT FROM test_sections WHERE passing_points IS NOT NULL);
    ASSERT NOT EXISTS (SELECT FROM test_questions WHERE max_answer_attempts IS NOT NULL);
END;
$$;
\else

DO $$
DECLARE
    t uuid;
    s uuid;
    extra uuid;
    q uuid;
    rev bigint;
    relation text;
    doc jsonb;
BEGIN
    FOREACH relation IN ARRAY ARRAY['tests','test_sections'] LOOP
        PERFORM pg_temp.reject(format('UPDATE %I SET passing_percent=NULL, passing_points=-0.0001', relation));
        PERFORM pg_temp.reject(format('UPDATE %I SET passing_percent=NULL, passing_points=''NaN''', relation));
        PERFORM pg_temp.reject(format('UPDATE %I SET passing_percent=NULL, passing_points=100000000000000', relation), '22003');
        PERFORM pg_temp.reject(format('UPDATE %I SET passing_percent=0, passing_points=0', relation));
    END LOOP;
    PERFORM pg_temp.reject('UPDATE test_questions SET max_answer_attempts=0');
    PERFORM pg_temp.reject('UPDATE test_questions SET max_answer_attempts=-1');

    INSERT INTO tests(name,status) VALUES ('Пороги','archive') RETURNING id INTO t;
    INSERT INTO test_sections(test_id,name,sort_order,selection_mode,selection_count)
        VALUES (t,'Выборка',1,'random',2) RETURNING id INTO s;
    -- Самый дешёвый необязательный вопрос наследует баллы банка.
    WITH bank AS (
        INSERT INTO questions(title,default_points,status,content)
        SELECT cost::text,cost,'active','Вопрос' FROM unnest(ARRAY[3,5,7,9]) cost
        RETURNING id, default_points
    )
    INSERT INTO test_questions(test_id,section_id,question_id,sort_order,is_required)
    SELECT t,s,id,row_number() OVER (ORDER BY default_points DESC),default_points=3 FROM bank;
    SELECT question_id INTO STRICT q FROM test_questions WHERE section_id=s AND sort_order=3;

    -- Версия 1 требует общий процент, у раздела порог необязателен.
    ASSERT (SELECT NOT can_publish AND passing_mode='percent' FROM v_tests WHERE id=t);
    UPDATE tests SET passing_percent=0 WHERE id=t;
    ASSERT (SELECT can_publish AND status='archive' FROM v_tests WHERE id=t);
    UPDATE test_questions SET max_answer_attempts=1 WHERE test_id=t AND question_id=q;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET max_answer_attempts=NULL WHERE test_id=t AND question_id=q;
    UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"none"}' WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_percent=NULL, data='{"schema_version":2,"passing_mode":"none"}' WHERE id=t;
    ASSERT (SELECT can_publish AND passing_mode='none' AND passing_points IS NULL FROM v_tests WHERE id=t);
    UPDATE tests SET passing_percent=0 WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET data='{"schema_version":2,"passing_mode":"percent"}' WHERE id=t;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_percent=NULL WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=0 WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET data='{"schema_version":2,"passing_mode":"points"}' WHERE id=t;
    ASSERT (SELECT can_publish AND passing_mode='points' AND passing_points=0 FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=NULL WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=99999999999999.9999 WHERE id=t;
    ASSERT (SELECT NOT can_publish AND passing_points=99999999999999.9999 FROM v_tests WHERE id=t);

    UPDATE tests SET passing_points=8 WHERE id=t;
    UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"points"}' WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=8 WHERE id=s;
    ASSERT (SELECT can_publish AND selected_questions_count=2 FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=8.0001 WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=0 WHERE id=s;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=8.0001 WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=NULL, data='{"schema_version":2,"passing_mode":"percent"}' WHERE id=s;
    UPDATE tests SET passing_points=8 WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_percent=0 WHERE id=s;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"none"}' WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_percent=NULL WHERE id=s;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);

    SELECT revision INTO rev FROM tests WHERE id=t;
    UPDATE questions SET default_points=4.9999 WHERE id=q;
    ASSERT (SELECT NOT can_publish AND revision=rev FROM v_tests WHERE id=t);
    UPDATE test_questions SET points=5,max_answer_attempts=2147483647 WHERE test_id=t AND question_id=q;
    ASSERT (SELECT can_publish AND revision=rev+1 FROM v_tests WHERE id=t);
    UPDATE questions SET default_points=1 WHERE id=q;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET points=NULL,max_answer_attempts=NULL WHERE test_id=t AND question_id=q;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);

    -- Обязательный вопрос дороже остальных. Минимальная сумма равна 9 + 1.
    UPDATE test_questions SET is_required=(sort_order=1) WHERE section_id=s;
    UPDATE tests SET passing_points=10 WHERE id=t;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET selection_count=1 WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=9 WHERE id=t;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET is_required=true WHERE section_id=s AND sort_order=2;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET selection_count=5 WHERE id=s;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET selection_count=2 WHERE id=s;

    -- Два обязательных вопроса дают 16, второй раздел целиком добавляет 2,5.
    INSERT INTO test_sections(test_id,name,sort_order,passing_percent)
        VALUES (t,'Все вопросы',2,100) RETURNING id INTO extra;
    INSERT INTO questions(title,status,content) VALUES ('Дополнительный','active','Вопрос') RETURNING id INTO q;
    INSERT INTO test_questions(test_id,section_id,question_id,sort_order,points)
        VALUES (t,extra,q,1,2.5);
    UPDATE tests SET passing_points=18.5 WHERE id=t;
    ASSERT (SELECT can_publish AND selected_questions_count=3 FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=18.5001 WHERE id=t;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE tests SET passing_points=NULL, data='{"schema_version":2,"passing_mode":"none"}' WHERE id=t;
    UPDATE test_sections SET passing_percent=NULL, passing_points=2.5 WHERE id=extra;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"points"}' WHERE id=extra;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=2.5001 WHERE id=extra;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_sections SET passing_points=2.5 WHERE id=extra;

    -- Неизвестные версии и неверный тип режима не должны ломать чтение списка.
    UPDATE questions SET data='{"schema_version":3}' WHERE id=q;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE questions SET data='{"schema_version":2}' WHERE id=q;
    ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET data='{"schema_version":2}' WHERE section_id=extra;
    ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
    UPDATE test_questions SET data='{"schema_version":1,"custom":true}' WHERE section_id=extra;
    FOREACH doc IN ARRAY ARRAY[
        '{"schema_version":999999999999999999999999,"passing_mode":"none"}'::jsonb,
        '{"schema_version":2}', '{"schema_version":2,"passing_mode":null}',
        '{"schema_version":2,"passing_mode":["none"]}', '{"schema_version":2,"passing_mode":"other"}'
    ] LOOP
        UPDATE tests SET data=doc WHERE id=t;
        ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
        UPDATE tests SET data='{"schema_version":2,"passing_mode":"none"}' WHERE id=t;
        UPDATE test_sections SET data=doc WHERE id=s;
        ASSERT NOT (SELECT can_publish FROM v_tests WHERE id=t);
        UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"none"}' WHERE id=s;
        ASSERT (SELECT can_publish FROM v_tests WHERE id=t);
    END LOOP;
END;
$$;
\endif
