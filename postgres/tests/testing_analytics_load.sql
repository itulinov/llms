-- Выполняется одним соединением после передачи публикаций и образцов
-- ответов из Go. Каждый выпуск load_batch фиксируется отдельной транзакцией
-- с обычными FK, защитными триггерами и отложенной проверкой всей выдачи.
DO $$
BEGIN
    IF current_database() !~ '^llms_load_[0-9a-f]{32}$'
        OR current_setting('server_version_num')::int / 10000 <> 17
        OR EXISTS (SELECT FROM test_assignments)
        OR (SELECT jsonb_array_length(docs) FROM pg_temp.load_input) <> 8 THEN
        RAISE EXCEPTION 'Нужна новая временная БД нагрузочного теста PostgreSQL 17';
    END IF;
END $$;

SET timezone='UTC';
CREATE FUNCTION pg_temp.load_id(kind text, n int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$ SELECT md5('llms-20-20261231/' || kind || '/' || n)::uuid $$;

CREATE TEMP TABLE editions AS
SELECT n, v, (snapshot#>>'{test,id}')::uuid AS test, pg_temp.load_id('edition',10*n+v) AS edition,
    (snapshot#>>'{sections,0,id}')::uuid AS section, snapshot, variants
FROM load_input, jsonb_to_recordset(docs) AS e(n int,v int,snapshot jsonb,variants jsonb);
CREATE TEMP TABLE patterns AS
SELECT edition,section,(doc->>'ok')::boolean AS ok, doc->'result' AS result,
    (doc->>'passed')::boolean AS passed, nullif(doc->>'grade','') AS grade, doc->'issues' AS issues
FROM editions,jsonb_array_elements(variants) doc;
CREATE TEMP TABLE questions_load AS
SELECT edition,ok,section,i::int AS pos,(q->>'item')::uuid AS item,(q->>'question')::uuid AS question,
    (q->>'rev')::int AS rev,(q->>'points')::numeric AS points,(q->>'correct')::boolean AS correct,
    q->'data' AS data,q->'answer' AS answer
FROM patterns,jsonb_array_elements(issues) WITH ORDINALITY x(q,i);

INSERT INTO accounts(id,login,password_hash,role) VALUES (pg_temp.load_id('admin',1),'load','disabled','admin');
INSERT INTO orgs(id,name) SELECT pg_temp.load_id('org',i),'Организация '||i FROM generate_series(1,4) i;
INSERT INTO subdivisions(id,name,org_id)
SELECT pg_temp.load_id('unit',i),'Подразделение '||i,pg_temp.load_id('org',1+(i-1)%4)
FROM generate_series(1,24) i;
INSERT INTO collaborators(id,lastname,login)
SELECT pg_temp.load_id('person',i),'Сотрудник '||i,'load.'||i FROM generate_series(1,10000) i;
INSERT INTO positions(id,name,subdivision_id,collaborator_id)
SELECT pg_temp.load_id('position',i),'Специалист',pg_temp.load_id('unit',1+floor(24*(i/10001.0)^2)::int),
    pg_temp.load_id('person',i) FROM generate_series(1,10000) i;
INSERT INTO tests(id,name,status,revision,data)
SELECT test,snapshot#>>'{test,name}','active',v,snapshot#>'{test,data}' FROM editions WHERE v=2;
INSERT INTO test_versions(id,test_id,version,source_revision,published_by,published_by_login,published_at,data)
SELECT edition,test,v,v,pg_temp.load_id('admin',1),'load',current_date-360+(v-1)*150,snapshot FROM editions;

CREATE TEMP TABLE cohort AS
SELECT i,pg_temp.load_id('person',i) AS person,
    CASE WHEN i%10<5 THEN 1 WHEN i%10<8 THEN 2 ELSE 3+i%2 END AS n
FROM generate_series(1,10000) i;
CREATE TEMP TABLE batch (
    i int, aid uuid, edition uuid, assigned timestamptz, state text, runs int, PRIMARY KEY(aid)
);
CREATE TEMP TABLE launches (
    i int, aid uuid, pid uuid PRIMARY KEY, edition uuid, started timestamptz, ok boolean, active boolean
);
ANALYZE cohort;
ANALYZE editions;
ANALYZE patterns;
ANALYZE questions_load;
ANALYZE collaborators;
ANALYZE positions;

CREATE FUNCTION pg_temp.load_batch(wave int) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    actor uuid := pg_temp.load_id('admin',1);
    run int;
BEGIN
    TRUNCATE batch;
    INSERT INTO batch
    SELECT i,pg_temp.load_id('assignment',wave*10000+i),edition,
        (SELECT anchor FROM load_input)-300+30*wave+2*((i-1)/1000),state,
        CASE WHEN state='completed' THEN 1+((i+wave)%3=0)::int
             WHEN state='in_progress' THEN 1 ELSE 0 END
    FROM cohort JOIN editions USING(n)
    CROSS JOIN LATERAL (SELECT CASE WHEN wave<9 OR i<=6000 THEN 'completed'
        WHEN i<=7000 THEN 'cancelled' WHEN i<=8000 THEN 'expired'
        WHEN i<=9000 THEN 'in_progress' ELSE 'assigned' END AS state) s
    WHERE v=1+wave/5;
    ANALYZE batch;

    INSERT INTO test_assignments(id,test_id,test_version_id,collaborator_id,source_type,creation_method,
        assigned_by,assignment_key,assigned_at,due_at,creation_operation_id,previous_assignment_id)
    SELECT aid,test,edition,person,'manual','manual',actor,aid::text,assigned,
        CASE WHEN state='expired' THEN assigned+interval '1 day'
            WHEN state='assigned' THEN (SELECT anchor FROM load_input)+10 END,
        pg_temp.load_id('operation',wave*10000+i),
        CASE WHEN wave>0 THEN pg_temp.load_id('assignment',(wave-1)*10000+i) END
    FROM batch JOIN cohort USING(i) JOIN editions USING(edition);
    INSERT INTO test_assignment_operations(id,action,actor_account_id,actor_login,idempotency_key,
        request_hash,assignment_id,accepted_revision,created_count,data,created_at)
    SELECT pg_temp.load_id('operation',wave*10000+i),CASE WHEN wave=0 THEN 'create' ELSE 'reassign' END,
        actor,'load',aid,sha256(uuid_send(aid)),aid,1,1,'{"schema_version":1}',assigned FROM batch;

    UPDATE test_assignments a SET status=b.state,finish_reason=CASE WHEN state='expired' THEN 'deadline' ELSE 'cancelled' END,
        finished_at=assigned+interval '1 day' FROM batch b WHERE a.id=aid AND state IN ('expired','cancelled');
    UPDATE test_assignments a SET status='in_progress',started_at=assigned+interval '1 minute',
        last_activity_at=assigned+interval '1 minute',attempts_started=runs FROM batch WHERE a.id=aid AND runs>0;
    -- Между пакетами все запуски могут быть закрыты. Обновляем оценку
    -- числа активных строк до вызовов guard_answer и guard_answer_event.
    ANALYZE test_assignments (status);

    FOR run IN 1..2 LOOP
        TRUNCATE launches;
        INSERT INTO launches
        SELECT i,aid,pg_temp.load_id('run',wave*20000+run*10000+i),edition,
            assigned+run*interval '1 minute',(i+run+wave)%4<>0,state='in_progress'
        FROM batch WHERE runs>=run;
        ANALYZE launches;
        INSERT INTO test_assignment_attempts(id,assignment_id,attempt_number,started_at,last_activity_at,
            issued_count,current_section_id,current_position,section_started_at,data)
        SELECT pid,aid,run,started,started,9,section,1,started,'{"schema_version":1,"sections":[]}'
        FROM launches JOIN editions USING(edition);
        ANALYZE test_assignment_attempts (status);
        INSERT INTO test_assignment_answers(id,assignment_id,attempt_id,question_id,question_revision,
            section_id,item_id,position,section_position,max_answer_attempts,max_score,data,started_at,
            answered_at,answer,is_correct,score)
        SELECT pg_temp.load_id('issue',wave*200000+run*100000+i*10+pos),aid,pid,question,rev,
            section,item,pos,pos,1,points,data,
            CASE WHEN NOT active OR pos=1 THEN started+(pos-1)*interval '1 second' END,
            CASE WHEN NOT active THEN started+pos*interval '1 second' END,
            CASE WHEN NOT active THEN answer END,CASE WHEN NOT active THEN correct END,
            CASE WHEN NOT active THEN CASE WHEN correct THEN points ELSE 0 END END
        FROM launches JOIN questions_load USING(edition,ok);
        INSERT INTO test_answer_attempts(id,assignment_answer_id,sequence_number,event_type,answer,is_correct,
            score,answered_at,created_at)
        SELECT b.id,b.id,1,'submitted',b.answer,b.is_correct,b.score,b.answered_at,b.answered_at
        FROM launches l JOIN test_assignment_answers b ON b.attempt_id=l.pid WHERE NOT active;

        UPDATE test_assignment_attempts p SET status='completed',finished_at=started+interval '9 seconds',
            last_activity_at=started+interval '9 seconds',current_position=9,finish_reason='submitted',
            score=(result->>'score')::numeric,max_score=(result->>'max_score')::numeric,
            score_percent=(result->>'score_percent')::numeric,is_passed=passed,is_diagnostic=passed IS NULL,grade=q.grade,
            data=jsonb_build_object('schema_version',1,'results',jsonb_build_array(result),'sections',
                jsonb_build_array(jsonb_build_object('section_id',section,'started_at',started,
                    'finished_at',started+interval '9 seconds','finish_reason','submitted')))
        FROM launches JOIN patterns q USING(edition,ok) WHERE p.id=pid AND NOT active;
    END LOOP;

    UPDATE test_assignments a SET status='completed',credited_attempt_id=p.id,score=p.score,max_score=p.max_score,
        score_percent=p.score_percent,is_passed=p.is_passed,grade=p.grade,finish_reason=p.finish_reason,
        last_activity_at=p.finished_at,finished_at=p.finished_at
    FROM batch JOIN test_assignment_attempts p ON p.assignment_id=aid AND p.attempt_number=runs
    WHERE a.id=aid AND state='completed';
    UPDATE test_assignments a SET invalidated_by=actor,invalidated_at=finished_at+interval '1 hour',
        invalidation_reason='Учебное аннулирование' FROM batch WHERE a.id=aid AND state='completed' AND i%37=0;
    INSERT INTO test_assignment_operations(id,action,actor_account_id,actor_login,idempotency_key,request_hash,
        assignment_id,accepted_revision,created_count,data)
    SELECT aid,'invalidate',actor,'load',pg_temp.load_id('invalidate',wave*10000+i),sha256(uuid_send(aid)),
        aid,a.revision,0,jsonb_build_object('schema_version',1,'reason',invalidation_reason)
    FROM batch JOIN test_assignments a ON a.id=aid WHERE invalidated_at IS NOT NULL;

    IF wave=4 THEN
        UPDATE subdivisions SET name='Новый отдел '||name;
    END IF;
END $$;

-- Кроме отложенных проверок БД сопоставляем всю выдачу с публикациями,
-- последними событиями и итогами. Пропуск строки не должен ускорить тест.
CREATE FUNCTION pg_temp.check_load() RETURNS boolean LANGUAGE sql AS $$
WITH totals AS (
    SELECT p.id, count(*) AS issued, sum(b.score) AS score, sum(b.max_score) AS possible,
        bool_and(q.item IS NOT NULL AND q.question=b.question_id AND q.rev=b.question_revision
            AND q.points=b.max_score AND q.section=b.section_id AND q.pos=b.position AND q.data=b.data
            AND CASE WHEN p.status='completed' THEN e.id IS NOT NULL AND e.event_type='submitted'
                AND (b.answer,b.is_correct,b.score,b.answered_at) IS NOT DISTINCT FROM
                    (e.answer,e.is_correct,e.score,e.answered_at)
                AND b.score=CASE WHEN b.is_correct THEN b.max_score ELSE 0 END
                ELSE e.id IS NULL AND b.answer IS NULL END) AS valid
    FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id
    JOIN test_assignment_answers b ON b.attempt_id=p.id
    LEFT JOIN questions_load q ON q.edition=a.test_version_id AND q.ok AND q.item=b.item_id
    LEFT JOIN test_answer_attempts e ON e.assignment_answer_id=b.id AND e.sequence_number=1
    GROUP BY p.id
)
SELECT count(*)=129000 AND count(DISTINCT possible)=2 AND count(*) FILTER (WHERE p.is_diagnostic)>0
    AND bool_and(t.valid AND t.issued=p.issued_count AND (p.status='in_progress' OR
        (p.score,p.max_score,p.score_percent,p.is_passed,p.grade) IS NOT DISTINCT FROM
        (t.score,t.possible,round(100*t.score/t.possible,2),
            CASE WHEN NOT p.is_diagnostic THEN t.score*100>=75*t.possible END,
            CASE WHEN t.score*100>=74.99*t.possible THEN 'Зачёт' ELSE 'Повторить' END)))
    AND (SELECT count(DISTINCT status)=5 AND count(DISTINCT org_id)=4
        AND count(DISTINCT subdivision_name)=48 AND count(DISTINCT test_version_id)=8
        AND count(previous_assignment_id)=90000 AND count(invalidated_at)=2592
        AND count(*) FILTER (WHERE status='completed')=96000 FROM test_assignments)
    AND (SELECT count(DISTINCT q#>>'{question,type}')=6 FROM test_versions,
        jsonb_array_elements(data#>'{sections,0,items}') q)
FROM totals t JOIN test_assignment_attempts p ON p.id=t.id
$$;
