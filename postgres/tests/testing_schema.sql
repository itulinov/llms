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
    IF to_regclass('test_assignment_attempts') IS NULL THEN
        UPDATE test_assignments SET status='in_progress', started_at=now() WHERE status='assigned';
    ELSE
        UPDATE test_assignments SET status='in_progress', started_at=now(), attempts_started=1 WHERE status='assigned';
        INSERT INTO test_assignment_attempts(assignment_id, attempt_number, started_at, issued_count)
        SELECT id, 1, started_at, 6 FROM test_assignments WHERE status='in_progress';
        INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,question_revision,
            section_id,item_id,position,section_position,max_score,max_answer_attempts)
        SELECT a.id,p.id,i.question_id,2,i.section_id,i.id,row_number() OVER (PARTITION BY a.id ORDER BY i.id),
            row_number() OVER (PARTITION BY a.id,i.section_id ORDER BY i.id),1,1
        FROM test_assignments a JOIN test_questions i ON i.test_id=a.test_id
        JOIN test_assignment_attempts p ON p.assignment_id=a.id;
        UPDATE test_assignment_attempts SET status='cancelled',finish_reason='cancelled',finished_at=now()
            WHERE assignment_id=(SELECT id FROM test_assignments WHERE assignment_key='d');
    END IF;
    UPDATE test_assignments SET status='cancelled', finish_reason='cancelled' WHERE assignment_key='d';
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''in_progress'',started_at=now() WHERE status=''cancelled''');
    PERFORM pg_temp.reject('UPDATE test_assignments SET started_at=now()+interval ''1 hour'' WHERE status=''in_progress''');
    UPDATE collaborators SET lastname='Сидоров';
    UPDATE subdivisions SET name='Другой отдел';
    ASSERT (SELECT collaborator_fullname='Иванов' AND subdivision_name='Отдел' AND position_name='Специалист'
        AND org_name='Филиал' AND test_name='Экзамен' FROM v_test_assignments WHERE id=aid);

    IF to_regclass('test_assignment_attempts') IS NULL THEN
        INSERT INTO test_assignment_answers(assignment_id,question_id,question_revision,section_id,item_id,position,max_score)
        SELECT a.id,i.question_id,2,i.section_id,i.id,row_number() OVER (PARTITION BY a.id ORDER BY i.id),1
        FROM test_assignments a JOIN test_questions i ON i.test_id=a.test_id WHERE a.status='in_progress';
    END IF;
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET question_id=gen_random_uuid()');
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET score=2');
    UPDATE test_assignment_answers SET started_at=now() WHERE position<=2
        AND assignment_id IN (SELECT id FROM test_assignments WHERE status='in_progress');
    UPDATE test_assignment_answers SET answered_at=now(), answer='{"schema_version":1,"text":"Да"}',
        score=CASE WHEN assignment_id=aid THEN 1 ELSE 0 END, is_correct=(assignment_id=aid)
        WHERE position=1 AND revision=2;
    UPDATE test_assignment_answers SET answer=NULL WHERE position=1 AND revision=2;
    ASSERT NOT FOUND;
    UPDATE test_assignment_answers SET score=0 WHERE answer IS NULL
        AND assignment_id IN (SELECT id FROM test_assignments WHERE status='in_progress');
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''completed'' WHERE status=''in_progress''');
    IF to_regclass('test_assignment_attempts') IS NULL THEN
        UPDATE test_assignments SET status='completed', finished_at=now(), finish_reason='submitted',
            score=CASE WHEN id=aid THEN 1 ELSE 0 END, max_score=6,
            score_percent=CASE WHEN id=aid THEN 16.67 ELSE 0 END, is_passed=(id=aid),
            valid_until=now() WHERE status='in_progress';
    ELSE
        INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,event_type,answer,is_correct,score,answered_at)
        SELECT id,1,'submitted',answer,is_correct,score,answered_at FROM test_assignment_answers WHERE answer IS NOT NULL;
        UPDATE test_assignment_attempts SET status='completed', finished_at=now(), finish_reason='submitted',
            score=CASE WHEN assignment_id=aid THEN 1 ELSE 0 END, max_score=6, is_diagnostic=false,
            score_percent=CASE WHEN assignment_id=aid THEN 16.67 ELSE 0 END, is_passed=(assignment_id=aid)
            WHERE status='in_progress';
        UPDATE test_assignments a SET status='completed',finished_at=p.finished_at,finish_reason=p.finish_reason,
            credited_attempt_id=p.id, score=p.score,max_score=p.max_score,score_percent=p.score_percent,
            is_passed=p.is_passed,valid_until=now()
        FROM test_assignment_attempts p WHERE p.assignment_id=a.id AND p.status='completed';
        SET CONSTRAINTS ALL IMMEDIATE;
    END IF;
    ASSERT (SELECT count(*)=2 AND bool_and(NOT is_current) FROM v_test_results);
    ASSERT (SELECT sum(issued_count)=12 AND sum(opened_count)=4 AND sum(answered_count)=2
        AND sum(skipped_count)=10 AND sum(opened_skipped_count)=2 AND sum(not_opened_count)=8
        AND sum(correct_count)=1 AND max(correct_percent_answered)=50
        AND count(correct_percent_answered)=1 FROM v_test_question_statistics);
    PERFORM pg_temp.reject('UPDATE test_assignment_answers SET score=0');
    PERFORM pg_temp.reject('DELETE FROM test_assignment_answers');
    PERFORM pg_temp.reject('TRUNCATE test_assignment_answers CASCADE');
    PERFORM pg_temp.reject('TRUNCATE test_versions CASCADE');
    PERFORM pg_temp.reject('UPDATE test_assignments SET score=0 WHERE status=''completed''');
    PERFORM pg_temp.reject('UPDATE test_assignments SET status=''in_progress'' WHERE status=''completed''');
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now(),invalidated_by=%L,
        invalidation_reason='' '' WHERE status=''completed''',actor));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now(),invalidated_by=%L,
        invalidation_reason=''Ошибка'',score=0 WHERE id=%L',actor,aid));
    SET CONSTRAINTS ALL DEFERRED;
    UPDATE test_assignments SET invalidated_at=now(),invalidated_by=actor,invalidation_reason='Ошибка'
        WHERE status='completed';
    IF to_regclass('test_assignment_operations') IS NOT NULL THEN
        INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,idempotency_key,
            request_hash,assignment_id,accepted_revision,created_count,data)
        SELECT 'invalidate',actor,'author',gen_random_uuid(),sha256('invalidate'),id,revision,0,
            jsonb_build_object('schema_version',1,'reason',invalidation_reason)
        FROM test_assignments WHERE status='completed';
        SET CONSTRAINTS ALL IMMEDIATE;
    END IF;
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

-- При отложенной проверке ошибка должна обнаруживаться не позднее COMMIT.
CREATE FUNCTION pg_temp.reject_deferred(stmt text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    BEGIN
        EXECUTE stmt;
        SET CONSTRAINTS ALL IMMEDIATE;
    EXCEPTION WHEN check_violation THEN RETURN;
    END;
    RAISE EXCEPTION 'Ожидалось нарушение согласованности для %', stmt;
END;
$$;
SET CONSTRAINTS ALL DEFERRED;
DO $$
DECLARE
    aid uuid;
    first_id uuid;
    second_id uuid;
    first_answer uuid;
    second_answer uuid;
    foreign_id uuid := (SELECT credited_attempt_id FROM test_assignments WHERE assignment_key='a');
    item test_questions := (SELECT i FROM test_questions i LIMIT 1);
    relation text;
    at_start timestamptz := now() - interval '1 hour';
BEGIN
    INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
    SELECT test_id,test_version_id,collaborator_id,'manual','manual','diag' FROM test_assignments
        WHERE assignment_key='a' RETURNING id INTO aid;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignments SET status=''in_progress'',
        started_at=now(), attempts_started=1 WHERE id=%L',aid));

    UPDATE test_assignments SET due_at=now()+interval '1 day' WHERE id=aid;
    UPDATE test_assignments SET status='in_progress', started_at=at_start, attempts_started=1,
        effective_due_at=now()+interval '1 day' WHERE id=aid;
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_attempts(assignment_id,attempt_number,
        started_at,issued_count,effective_due_at) VALUES (%L,1,%L,1,now())',aid,at_start));
    INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (aid,1,at_start,1) RETURNING id INTO first_id;
    PERFORM pg_temp.reject_deferred('SELECT 1'); -- Вариант без выданного вопроса.
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (%L,2,now(),1)',aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET effective_due_at=NULL WHERE id=%L',aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET time_limit_seconds=300 WHERE id=%L',aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET org_name=''Замена'' WHERE id=%L',aid));
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,
        question_revision,section_id,item_id,position,section_position,max_score,max_answer_attempts)
        VALUES (%L,%L,%L,1,%L,%L,1,1,2,1)',aid,foreign_id,item.question_id,item.section_id,item.id));
    INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,question_revision,
        section_id,item_id,position,section_position,max_score,max_answer_attempts,started_at)
    VALUES (aid,first_id,item.question_id,1,item.section_id,item.id,1,1,2,1,at_start)
        RETURNING id INTO first_answer;
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignments SET credited_attempt_id=%L WHERE id=%L',first_id,aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET credited_attempt_id=%L WHERE id=%L',foreign_id,aid),'23503');
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignment_attempts SET status=''cancelled'' WHERE id=%L;
        UPDATE test_assignments SET status=''cancelled'',credited_attempt_id=%L WHERE id=%L',first_id,first_id,aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET data=''{"schema_version":1,"x":1}'' WHERE id=%L',first_answer));
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET section_position=2 WHERE id=%L',first_answer));
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET max_answer_attempts=2 WHERE id=%L',first_answer));
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignment_answers SET answer=''{"schema_version":1,"text":"Да"}'',
        score=2,is_correct=true,answered_at=now() WHERE id=%L',first_answer));

    -- Повторная правка однократного ответа не расходует попыток.
    UPDATE test_assignment_answers SET answer='{"schema_version":1,"text":"Нет"}',score=0,is_correct=false,
        answered_at=at_start WHERE id=first_answer;
    INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,event_type,answer,score,is_correct,answered_at)
        SELECT id,1,'submitted',answer,score,is_correct,answered_at FROM test_assignment_answers WHERE id=first_answer;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignment_answers SET score=1 WHERE id=%L',first_answer));
    UPDATE test_assignment_answers SET answer=NULL,score=NULL,is_correct=NULL,answered_at=NULL WHERE id=first_answer;
    INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,event_type) VALUES (first_answer,2,'cleared');
    UPDATE test_assignment_answers SET answer='{"schema_version":1,"text":"Да"}',score=2,is_correct=true,
        answered_at=at_start+interval '5 seconds' WHERE id=first_answer;
    INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,event_type,answer,score,is_correct,answered_at)
        SELECT id,3,'submitted',answer,score,is_correct,answered_at FROM test_assignment_answers WHERE id=first_answer;
    PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET status=''completed'',finished_at=now(),
        finish_reason=''submitted'',score=2,max_score=2,score_percent=100,is_diagnostic=false WHERE id=%L',first_id));
    UPDATE test_assignment_attempts SET status='completed', finished_at=at_start+interval '10 seconds',
        finish_reason='submitted',score=2,max_score=2,score_percent=100,is_diagnostic=true,grade='A'
        WHERE id=first_id;
    PERFORM pg_temp.reject_deferred('SELECT 1'); -- Нет зачёта.
    UPDATE test_assignments SET credited_attempt_id=first_id,next_attempt_at=at_start+interval '1 minute' WHERE id=aid;
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET time_limit_seconds=600 WHERE id=%L',aid));
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    ASSERT (SELECT active_attempt_id IS NULL AND credited_attempt_number=1 AND score IS NULL
        AND next_attempt_at IS NOT NULL FROM v_test_assignments WHERE id=aid);
    -- Продление в интервале ожидания не переписывает срок и результат
    -- первой попытки. При повторном запуске действует уже новый срок.
    PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET effective_due_at=now() WHERE id=%L',first_id));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET due_at=now()+interval ''2 days'',
        effective_due_at=now()+interval ''2 days'',next_attempt_at=NULL WHERE id=%L',aid));
    UPDATE test_assignments SET due_at=now()+interval '2 days',effective_due_at=now()+interval '2 days',
        next_timeout_at=now()+interval '2 days' WHERE id=aid;
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    ASSERT (SELECT next_attempt_at=at_start+interval '1 minute' FROM test_assignments WHERE id=aid);
    ASSERT NOT EXISTS (SELECT FROM v_test_results);
    PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET status=''in_progress'' WHERE id=%L',first_id));
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET score=0 WHERE id=%L',first_answer));
    PERFORM pg_temp.reject(format('INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,event_type)
        VALUES (%L,4,''cleared'')',first_answer));
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (%L,1,now(),1)',aid));
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (%L,3,now(),1)',aid));

    -- Второй запуск, то же размещение, другие ответы. В статистику входит только первый.
    UPDATE test_assignments SET attempts_started=2,next_attempt_at=NULL WHERE id=aid;
    INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count)
        VALUES (aid,2,now()-interval '20 seconds',2) RETURNING id INTO second_id;
    INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,question_revision,
        section_id,item_id,position,section_position,max_score,max_answer_attempts,started_at)
    VALUES (aid,second_id,item.question_id,1,item.section_id,item.id,1,1,2,2,now()-interval '20 seconds')
        RETURNING id INTO second_answer;
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,
        question_revision,section_id,item_id,position,section_position,max_score,max_answer_attempts)
        SELECT assignment_id,attempt_id,question_id,question_revision,section_id,item_id,2,2,2,2
        FROM test_assignment_answers WHERE id=%L',second_answer),'23505');
    INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,question_revision,
        section_id,item_id,position,section_position,max_score,max_answer_attempts)
    SELECT aid,second_id,question_id,1,section_id,id,2,2,2,1
    FROM test_questions WHERE section_id=item.section_id AND id<>item.id LIMIT 1;
    ASSERT (SELECT count(*)=1 AND bool_and(attempts_started=2 AND active_attempt_number=2
        AND active_attempt_id=second_id AND credited_attempt_id=first_id AND started_at=at_start)
        FROM v_test_assignments WHERE id=aid);
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignments SET attempts_started=3 WHERE id=%L',aid));
    UPDATE test_assignment_answers SET answer='{"schema_version":1,"text":"Нет"}',score=0,is_correct=false,
        attempts_used=1,answered_at=now()-interval '5 seconds' WHERE id=second_answer;
    INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,attempt_number,event_type,answer,score,is_correct,answered_at)
        SELECT id,1,1,'submitted',answer,score,is_correct,answered_at FROM test_assignment_answers WHERE id=second_answer;
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET answered_at=now() WHERE id=%L',second_answer));
    UPDATE test_assignment_answers SET answer='{"schema_version":1,"text":"Да"}',score=2,is_correct=true,
        attempts_used=2,answer_locked=true,answered_at=now() WHERE id=second_answer;
    INSERT INTO test_answer_attempts(assignment_answer_id,sequence_number,attempt_number,event_type,answer,score,is_correct,answered_at)
        SELECT id,2,2,'submitted',answer,score,is_correct,answered_at FROM test_assignment_answers WHERE id=second_answer;
    PERFORM pg_temp.reject(format('UPDATE test_assignment_answers SET answer_locked=false WHERE id=%L',second_answer));
    UPDATE test_assignment_answers SET score=0 WHERE attempt_id=second_id AND position=2;
    UPDATE test_assignment_attempts SET status='completed',finished_at=now(),finish_reason='timeout',
        score=2,max_score=4,score_percent=50,is_diagnostic=true,grade='B' WHERE id=second_id;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignments SET status=''completed'',finished_at=now(),
        finish_reason=''submitted'',score=2,max_score=2,score_percent=100,grade=''B'' WHERE id=%L',aid));
    UPDATE test_assignments SET status='completed',finished_at=now(),finish_reason='submitted',
        score=2,max_score=2,score_percent=100,grade='A' WHERE id=aid;
    INSERT INTO test_assignment_commands(assignment_id,request_id,action,request_hash,attempt_id,accepted_revision)
    SELECT id,gen_random_uuid(),'finish',sha256('finish'),second_id,revision FROM test_assignments WHERE id=aid;
    PERFORM pg_temp.reject('INSERT INTO test_assignment_commands SELECT * FROM test_assignment_commands','23505');
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_commands(assignment_id,request_id,action,
        request_hash,attempt_id,accepted_revision) VALUES (%L,gen_random_uuid(),''finish'',sha256(''f''),%L,1)',aid,foreign_id),'23503');
    SET CONSTRAINTS ALL IMMEDIATE;
    ASSERT (SELECT count(*)=2 AND count(*) FILTER (WHERE is_credited AND id=first_id)=1
        FROM v_test_assignment_attempts WHERE assignment_id=aid);
    ASSERT (SELECT effective_due_at=now()+interval '1 day' FROM test_assignment_attempts WHERE id=first_id);
    ASSERT (SELECT effective_due_at=now()+interval '2 days' FROM test_assignment_attempts WHERE id=second_id);
    ASSERT (SELECT count(*)=1 AND bool_and(duration_seconds=10 AND is_diagnostic AND is_passed IS NULL
        AND is_current AND grade='A' AND score_percent=100) FROM v_test_results);
    ASSERT (SELECT count(*)=1 AND sum(issued_count)=1 AND sum(correct_count)=1 AND sum(answered_count)=1
        FROM v_test_question_statistics);
    FOREACH relation IN ARRAY ARRAY['test_assignment_attempts','test_answer_attempts','test_assignment_commands'] LOOP
        PERFORM pg_temp.reject(format('UPDATE %I SET created_at=now()',relation));
        PERFORM pg_temp.reject(format('DELETE FROM %I',relation));
        PERFORM pg_temp.reject(format('TRUNCATE %I CASCADE',relation));
    END LOOP;
END;
$$;

-- Сначала меняется завершённое назначение, затем подтверждается именно
-- эта редакция. Любой из двух шагов по отдельности должен быть отклонён.
DO $$
DECLARE
    actor uuid := (SELECT id FROM accounts WHERE login='author');
    other_actor uuid;
    person uuid := (SELECT id FROM collaborators);
    aid uuid := (SELECT id FROM test_assignments WHERE assignment_key='diag');
    rev bigint := (SELECT revision FROM test_assignments WHERE id=aid);
    sample jsonb;
    bad jsonb;
    record_sql text := 'INSERT INTO test_assignment_operations
        SELECT * FROM jsonb_populate_record(NULL::test_assignment_operations,%L)';
BEGIN
    INSERT INTO accounts(login,password_hash,role) VALUES ('reviewer','hash','admin') RETURNING id INTO other_actor;
    sample := jsonb_build_object('id',gen_random_uuid(),'action','invalidate','actor_account_id',actor,
        'actor_login','author','idempotency_key',gen_random_uuid(),'request_hash',sha256('invalidate'),
        'assignment_id',aid,'accepted_revision',rev,'created_count',0,'created_at',clock_timestamp(),
        'data','{"schema_version":1,"reason":"Ошибка"}'::jsonb);
    PERFORM pg_temp.reject(format(record_sql,sample));
    SET CONSTRAINTS ALL DEFERRED;
    PERFORM pg_temp.reject_deferred(format('UPDATE test_assignments SET invalidated_at=now(),
        invalidated_by=%L,invalidation_reason=''Ошибка'' WHERE id=%L',actor,aid));
    sample := sample || jsonb_build_object('accepted_revision',rev+1);
    -- При совпадающем тексте причины отдельно проверяем тип JSON и пробельные символы.
    FOREACH bad IN ARRAY ARRAY['123'::jsonb, to_jsonb(E' \t\n'::text)] LOOP
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now(),
            invalidated_by=%L,invalidation_reason=%L WHERE id=%L;',actor,bad #>> '{}',aid)
            || format(record_sql,jsonb_set(sample,'{data,reason}',bad)));
    END LOOP;
    UPDATE test_assignments SET invalidated_at=now(),invalidated_by=actor,invalidation_reason='Ошибка' WHERE id=aid;
    FOREACH bad IN ARRAY ARRAY[
        '{"data":{"schema_version":1}}'::jsonb, '{"data":{"schema_version":1,"reason":null}}',
        '{"data":{"schema_version":1,"reason":""}}', '{"data":{"schema_version":1,"reason":"Другая"}}',
        '{"actor_account_id":null}', jsonb_build_object('actor_collaborator_id',person),
        jsonb_build_object('actor_account_id',other_actor,'actor_login','reviewer'),
        '{"actor_login":"reviewer"}', '{"assignment_id":null}', '{"accepted_revision":null}',
        jsonb_build_object('assignment_id',(SELECT id FROM test_assignments WHERE assignment_key='c')),
        jsonb_build_object('accepted_revision',rev), '{"created_count":1}'
    ] LOOP
        PERFORM pg_temp.reject(format(record_sql,sample || bad));
    END LOOP;
    EXECUTE format(record_sql,sample);
    SET CONSTRAINTS ALL IMMEDIATE;
    PERFORM pg_temp.reject(format(record_sql,sample || jsonb_build_object(
        'id',gen_random_uuid(),'idempotency_key',gen_random_uuid())),'23505');
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=now() WHERE id=%L',aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET invalidated_at=NULL,
        invalidated_by=NULL,invalidation_reason=NULL WHERE id=%L',aid));
    PERFORM pg_temp.reject(format('UPDATE test_assignment_operations SET data=''{"schema_version":1}''
        WHERE assignment_id=%L',aid));
    PERFORM pg_temp.reject(format('DELETE FROM test_assignment_operations WHERE assignment_id=%L',aid));
    ASSERT (SELECT a.status='completed' AND a.revision=rev+1 AND a.score=2 AND a.grade='A'
        AND a.invalidated_by=o.actor_account_id AND a.invalidation_reason=o.data->>'reason'
        AND a.revision=o.accepted_revision AND a.invalidated_at=o.created_at
        FROM test_assignments a JOIN test_assignment_operations o ON o.assignment_id=a.id
        WHERE a.id=aid AND o.action='invalidate');
    ASSERT NOT EXISTS (SELECT FROM v_test_results);
    ASSERT NOT EXISTS (SELECT FROM v_test_question_statistics);
    ASSERT (SELECT count(*)=3 FROM test_answer_attempts e JOIN test_assignment_answers b ON b.id=e.assignment_answer_id
        JOIN test_assignments a ON a.credited_attempt_id=b.attempt_id WHERE a.id=aid);
END;
$$;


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

-- Один ключ у администратора и сотрудника, даже если их UUID совпадают.
-- Назначение записывается до неизменяемого подтверждения операции.
SET CONSTRAINTS ALL DEFERRED;
DO $$
DECLARE
    actor uuid := (SELECT id FROM accounts WHERE login='author');
    second_actor uuid;
    second_person uuid;
    t uuid := (SELECT test_id FROM test_versions WHERE version=1);
    v uuid := (SELECT id FROM test_versions WHERE version=1);
    v2 uuid := (SELECT id FROM test_versions WHERE version=2);
    other_v uuid;
    other_t uuid := (SELECT id FROM tests WHERE name='Другой');
    request uuid := gen_random_uuid();
    op uuid := gen_random_uuid();
    first_id uuid;
    repeat_id uuid;
    sample jsonb;
    bad jsonb;
    assign_sql text := 'INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,assignment_key,
        source_type,creation_method,assigned_by,creation_operation_id,previous_assignment_id)
        VALUES (%L,%L,%L,gen_random_uuid()::text,''manual'',''manual'',%L,%L,%L)';
BEGIN
    INSERT INTO collaborators(id,lastname,login) VALUES (actor,'Смирнов','employee');
    INSERT INTO collaborators(lastname) VALUES ('Петров') RETURNING id INTO second_person;
    INSERT INTO accounts(login,password_hash,role) VALUES ('other','hash','admin') RETURNING id INTO second_actor;
    INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
    VALUES (other_t,1,1,actor,'author','{"schema_version":1}') RETURNING id INTO other_v;

    PERFORM pg_temp.reject(format(assign_sql,t,v,actor,actor,op,NULL) || '; SET CONSTRAINTS ALL IMMEDIATE','23503');
    EXECUTE format(assign_sql,t,v,actor,actor,op,NULL) || ' RETURNING id' INTO first_id;
    PERFORM pg_temp.reject(format(assign_sql,t,v2,actor,actor,gen_random_uuid(),NULL),'23505');
    PERFORM pg_temp.reject(format(assign_sql,t,v,second_person,actor,gen_random_uuid(),first_id));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET creation_operation_id=NULL WHERE id=%L',first_id));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET assigned_by=NULL WHERE id=%L',first_id));

    -- Сверяем тип и форму подтверждения независимо от повторов ключа.
    sample := jsonb_build_object('id',op,'action','create','actor_account_id',actor,'actor_login','author',
        'idempotency_key',request,'request_hash',sha256('create'),'assignment_id',first_id,
        'accepted_revision',1,'created_count',1,'data','{"schema_version":1}'::jsonb,'created_at',now());
    FOREACH bad IN ARRAY ARRAY[
        '{"action":"unknown"}'::jsonb, '{"actor_account_id":null}', '{"actor_login":" "}',
        jsonb_build_object('actor_collaborator_id',actor), jsonb_build_object('actor_account_id',second_actor),
        '{"action":"self_assign"}', '{"action":"reassign"}', '{"assignment_id":null}',
        '{"accepted_revision":0}', '{"accepted_revision":null}', '{"created_count":0}',
        '{"action":"bulk_create"}', '{"data":{}}', '{"request_hash":"short"}'
    ] LOOP
        PERFORM pg_temp.reject(format('INSERT INTO test_assignment_operations
            SELECT * FROM jsonb_populate_record(NULL::test_assignment_operations,%L)',sample || bad));
    END LOOP;
    INSERT INTO test_assignment_operations SELECT * FROM jsonb_populate_record(NULL::test_assignment_operations,sample);
    SET CONSTRAINTS ALL IMMEDIATE;
    SET CONSTRAINTS ALL DEFERRED;
    PERFORM pg_temp.reject(format(assign_sql,t,v,second_person,actor,op,NULL));

    -- Одинаковый ключ того же автора конфликтует даже для другого действия.
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,
        idempotency_key,request_hash,assignment_id,accepted_revision,created_count,data)
        VALUES (''update'',%L,''author'',%L,sha256(''update''),%L,1,0,''{"schema_version":1}'')',
        actor,request,first_id),'23505');
    UPDATE test_assignments SET available_from=now(),due_at=now()+interval '1 day',time_limit_seconds=600
        WHERE id=first_id;
    INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data)
    SELECT 'update',second_actor,'other',request,sha256('update'),id,revision,0,
        jsonb_build_object('schema_version',1,'before','{}'::jsonb,'after',jsonb_build_object('due_at',due_at))
        FROM test_assignments WHERE id=first_id;
    UPDATE test_assignments SET status='cancelled',finish_reason='cancelled',finished_at=now() WHERE id=first_id;
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,
        idempotency_key,request_hash,assignment_id,accepted_revision,created_count,data)
        VALUES (''cancel'',%L,''author'',gen_random_uuid(),sha256(''cancel''),%L,3,0,
        ''{"schema_version":1,"reason":" "}'' )',actor,first_id));
    INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data)
    VALUES ('cancel',actor,'author',gen_random_uuid(),sha256('cancel'),first_id,3,0,
        '{"schema_version":1,"reason":"Перенос"}');

    op := gen_random_uuid();
    PERFORM pg_temp.reject(format(assign_sql,t,v2,second_person,actor,op,first_id),'23503');
    PERFORM pg_temp.reject(format(assign_sql,other_t,other_v,actor,actor,op,first_id),'23503');
    EXECUTE format(assign_sql,t,v2,actor,actor,op,first_id) || ' RETURNING id' INTO repeat_id;
    INSERT INTO test_assignment_operations(id,action,actor_account_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data)
    VALUES (op,'reassign',actor,'author',gen_random_uuid(),sha256('repeat'),repeat_id,1,1,'{"schema_version":1}');
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET previous_assignment_id=NULL WHERE id=%L',repeat_id));
    PERFORM pg_temp.reject(format('UPDATE test_assignments SET due_at=now() WHERE id=%L',first_id));
    ASSERT (SELECT status='cancelled' AND revision=3 AND test_version_id=v FROM test_assignments WHERE id=first_id);

    op := gen_random_uuid();
    INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,
        assignment_key,creation_operation_id)
    VALUES (other_t,other_v,actor,'self','self','self_014',op) RETURNING id INTO first_id;
    INSERT INTO test_assignment_operations(id,action,actor_collaborator_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data)
    VALUES (op,'self_assign',actor,'employee',request,sha256('self'),first_id,1,1,'{"schema_version":1}');
    ASSERT (SELECT count(*)=3 FROM test_assignment_operations WHERE idempotency_key=request);
    PERFORM pg_temp.reject('INSERT INTO test_assignment_operations(id,action,actor_collaborator_id,actor_login,
        idempotency_key,request_hash,assignment_id,accepted_revision,created_count,data)
        SELECT gen_random_uuid(),action,actor_collaborator_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data FROM test_assignment_operations WHERE action=''self_assign''','23505');

    op := gen_random_uuid();
    INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,assignment_key,
        source_type,creation_method,assigned_by,creation_operation_id)
    SELECT t,v,id,gen_random_uuid()::text,'manual','manual',actor,op FROM collaborators WHERE id<>actor;
    PERFORM pg_temp.reject(format('INSERT INTO test_assignment_operations(id,action,actor_account_id,actor_login,
        idempotency_key,request_hash,created_count,data) VALUES (%L,''bulk_create'',%L,''author'',
        gen_random_uuid(),sha256(''bulk''),1,''{"schema_version":1}'')',op,actor));
    INSERT INTO test_assignment_operations(id,action,actor_account_id,actor_login,idempotency_key,
        request_hash,created_count,data)
    VALUES (op,'bulk_create',actor,'author',gen_random_uuid(),sha256('bulk'),2,'{"schema_version":1}');
    SET CONSTRAINTS ALL IMMEDIATE;
    ASSERT (SELECT count(*)=2 FROM test_assignments WHERE creation_operation_id=op);
    PERFORM pg_temp.reject('UPDATE test_assignment_operations SET actor_login=''replacement''');
    PERFORM pg_temp.reject('DELETE FROM test_assignment_operations');
    PERFORM pg_temp.reject('TRUNCATE test_assignment_operations CASCADE');
END;
$$;

-- Политика и лимит берутся из закреплённой публикации. Индивидуальные
-- 600 секунд у hard заменяют 900 секунд публикации и не начинаются заново.
DO $$
DECLARE
    actor uuid := (SELECT id FROM accounts WHERE login='author');
    person uuid := (SELECT id FROM collaborators WHERE lastname='Сидоров');
    item test_questions := (SELECT i FROM test_questions i JOIN tests t ON t.id=i.test_id
        WHERE t.name='Новое название' LIMIT 1);
    policy text;
    version_number integer := 2;
    publication uuid;
    aid uuid;
    pid uuid;
    start_time timestamptz;
    original_due timestamptz;
    original_expiry timestamptz;
    new_due timestamptz;
    new_expiry timestamptz;
    deadline timestamptz;
    change_root text;
    change_attempt text;
BEGIN
    FOR policy,start_time IN VALUES ('hard',now()-interval '30 seconds'), ('soft',now()-interval '30 seconds'),
        ('require_full_time',now()-interval '30 seconds'), ('hard',now()-interval '10 minutes')
    LOOP
        SET CONSTRAINTS ALL DEFERRED;
        version_number := version_number+1;
        original_due := start_time + CASE WHEN policy='require_full_time' THEN interval '20 minutes' ELSE interval '5 minutes' END;
        original_expiry := start_time + CASE WHEN policy='hard' THEN interval '5 minutes' ELSE interval '15 minutes' END;
        new_expiry := start_time + CASE WHEN policy='hard' THEN interval '10 minutes' ELSE interval '15 minutes' END;
        new_due := start_time+interval '1 hour';
        deadline := start_time+interval '2 minutes';
        INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
        VALUES (item.test_id,version_number,1,actor,'author',
            jsonb_build_object('schema_version',3,'test',jsonb_build_object('time_limit_seconds',900,
            'completion_period_days',1,'data',jsonb_build_object('schema_version',2,'deadline_policy',policy))))
        RETURNING id INTO publication;
        INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,assignment_key,source_type,
            creation_method,due_at,time_limit_seconds)
        VALUES (item.test_id,publication,person,'deadline_'||version_number,'manual','manual',original_due,
            CASE WHEN policy='hard' THEN 600 END) RETURNING id INTO aid;
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET effective_due_at=due_at WHERE id=%L',aid));
        UPDATE test_assignments SET status='in_progress',started_at=start_time,attempts_started=1,
            effective_due_at=due_at,expires_at=original_expiry,next_timeout_at=deadline WHERE id=aid;
        INSERT INTO test_assignment_attempts(assignment_id,attempt_number,started_at,issued_count,effective_due_at,
            expires_at,section_started_at,section_deadline)
        VALUES (aid,1,start_time,1,original_due,original_expiry,start_time,start_time+interval '3 minutes')
        RETURNING id INTO pid;
        INSERT INTO test_assignment_answers(assignment_id,attempt_id,question_id,question_revision,section_id,
            item_id,position,section_position,max_score,max_answer_attempts,started_at,question_deadline)
        VALUES (aid,pid,item.question_id,1,item.section_id,item.id,1,1,1,1,start_time,deadline);
        SET CONSTRAINTS ALL IMMEDIATE;
        SET CONSTRAINTS ALL DEFERRED;

        change_root := format('UPDATE test_assignments SET due_at=%L,effective_due_at=%L,expires_at=%L WHERE id=%L',
            new_due,new_due,new_expiry,aid);
        IF original_due <= now() THEN
            -- Обработчик ещё не успел закрыть просроченную попытку.
            PERFORM pg_temp.reject(change_root);
            CONTINUE;
        END IF;
        change_attempt := format('UPDATE test_assignment_attempts SET effective_due_at=%L,expires_at=%L WHERE id=%L',
            new_due,new_expiry,pid);
        PERFORM pg_temp.reject_deferred(change_root);
        PERFORM pg_temp.reject_deferred(change_attempt);
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET available_from=started_at WHERE id=%L',aid));
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET due_at=NULL WHERE id=%L',aid));
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET due_at=now(),effective_due_at=now() WHERE id=%L',aid));
        PERFORM pg_temp.reject(format('UPDATE test_assignments SET due_at=started_at+interval ''48 hours'',
            effective_due_at=started_at+interval ''48 hours'' WHERE id=%L',aid));
        PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET expires_at=NULL WHERE id=%L',pid));
        PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET effective_due_at=NULL WHERE id=%L',pid));
        PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET effective_due_at=%L,
            expires_at=%L WHERE id=%L',new_due,new_due,pid));
        PERFORM pg_temp.reject(format('UPDATE test_assignment_attempts SET effective_due_at=%L,
            expires_at=%L,section_deadline=NULL WHERE id=%L',new_due,new_expiry,pid));

        EXECUTE change_root;
        EXECUTE change_attempt;
        INSERT INTO test_assignment_operations(action,actor_account_id,actor_login,idempotency_key,request_hash,
            assignment_id,accepted_revision,created_count,data)
        SELECT 'extend',actor,'author',gen_random_uuid(),sha256('extend'),id,revision,0,
            jsonb_build_object('schema_version',1,'before',jsonb_build_object('due_at',original_due),
                'after',jsonb_build_object('due_at',due_at)) FROM test_assignments WHERE id=aid;
        SET CONSTRAINTS ALL IMMEDIATE;
        ASSERT (SELECT a.revision=3 AND p.revision=2 AND a.effective_due_at=new_due
            AND p.effective_due_at=new_due AND p.expires_at=new_expiry AND a.expires_at=new_expiry
            AND a.next_timeout_at=deadline AND p.section_deadline=start_time+interval '3 minutes'
            AND b.question_deadline=deadline AND b.revision=1
            FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
            JOIN test_assignment_answers b ON b.attempt_id=p.id WHERE a.id=aid);
    END LOOP;
END;
$$;
\endif
