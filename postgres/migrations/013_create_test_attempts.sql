-- Выполнять в транзакции. До изменения схемы проверяем, что старые
-- прохождения можно продолжить без повторной выборки и запуска таймеров.
LOCK TABLE test_assignments, test_assignment_answers IN ACCESS EXCLUSIVE MODE;

-- До COMMIT команда migrate-013 должна восстановить каждую активную
-- попытку движком Go и подтвердить её UUID. Отложенный FK не даст
-- пропустить проверку при прямом запуске SQL или гонке со стартом.
CREATE TEMP TABLE verified_013 (
    assignment_id uuid PRIMARY KEY
) ON COMMIT DROP;
CREATE TEMP TABLE active_013 (
    assignment_id uuid PRIMARY KEY REFERENCES verified_013 DEFERRABLE INITIALLY DEFERRED,
    effective_due_at timestamptz
) ON COMMIT DROP;
CREATE TEMP TABLE issued_013 (
    answer_id uuid PRIMARY KEY,
    max_attempts integer NOT NULL,
    used integer NOT NULL,
    locked boolean NOT NULL,
    expired boolean NOT NULL,
    deadline timestamptz
) ON COMMIT DROP;

-- Без перемешивания порядок должен совпасть с публикацией. Как и Go,
-- допускаем разный регистр UUID, но не альтернативные формы записи PostgreSQL.
CREATE FUNCTION pg_temp.same_ids_013(ids jsonb, options jsonb, side text DEFAULT NULL, shuffled boolean DEFAULT true)
RETURNS boolean LANGUAGE sql AS $$
    WITH expected AS (
        SELECT lower(CASE WHEN side IS NULL THEN opt->>'id' ELSE opt->side->>'id' END) AS id, pos
        FROM jsonb_array_elements(options) WITH ORDINALITY AS e(opt, pos)
    ), issued AS (
        SELECT lower(value) AS id, ordinality AS pos FROM jsonb_array_elements_text(ids) WITH ORDINALITY
    )
    SELECT (SELECT count(*) = count(DISTINCT id) AND count(*) > 0 FROM expected)
       AND (SELECT count(*) = count(DISTINCT id) FROM issued)
       AND (SELECT array_agg(id ORDER BY CASE WHEN NOT shuffled THEN pos END, id) FROM expected)
         = (SELECT array_agg(id ORDER BY CASE WHEN NOT shuffled THEN pos END, id) FROM issued)
$$;

-- У 011 нет общего формата состояния. Принимаем только явно известные поля.
-- Ошибки типов JSON и дат также попадают в диагностику по UUID назначения.
CREATE FUNCTION pg_temp.restore_active_013(a test_assignments, snapshot jsonb, source_revision bigint)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    ver integer;
    policy text;
    due timestamptz;
    seconds integer;
    expiry timestamptz;
    section_start timestamptz;
    section_end timestamptz;
    section_boundary timestamptz;
    next_timer timestamptz;
    current_id uuid;
    pos integer;
    found_current boolean := false;
    previous_end timestamptz := a.started_at;
    previous_deadline timestamptz;
    finish_bound timestamptz;
    previous jsonb;
    -- Эти метки остаются в JSON и читаются Go как time.Time.
    timestamp_pattern CONSTANT text := '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]{1,6}0{0,3})?(Z|[+-][0-9]{2}:[0-9]{2})$';
    section_number integer := 0;
    section jsonb;
    expected integer;
    total integer := 0;
    part_count integer;
    prev_order integer;
    r record;
    kind text;
    options jsonb;
    order_data jsonb;
    answer_key text;
    extra_bytes bigint := 0;
    max_attempts integer;
    used integer;
    locked boolean;
    expired boolean;
    deadline timestamptz;
BEGIN
    ver := (snapshot->>'schema_version')::integer;
    policy := snapshot #>> '{test,data,deadline_policy}';
    due := a.due_at;
    seconds := coalesce(a.time_limit_seconds, (snapshot #>> '{test,time_limit_seconds}')::integer);
    expiry := a.started_at + seconds * interval '1 second';
    section_start := (a.data->>'section_started_at')::timestamptz;
    section_end := (a.data->>'section_deadline')::timestamptz;
    section_boundary := least(a.expires_at, section_end);
    next_timer := section_boundary;
    current_id := (a.data->>'current_section_id')::uuid;
    pos := (a.data->>'current_position')::integer;
    IF (ver IN (1,2,3) AND snapshot->>'grading_engine_version' = ver::text
        AND (snapshot #>> '{test,id}')::uuid = a.test_id
        AND (snapshot #>> '{test,revision}')::bigint = source_revision
        AND (snapshot #>> '{test,data,schema_version}') IN ('1','2')
        AND policy IN ('hard','soft','require_full_time')
        AND a.data->>'schema_version' = '1' AND jsonb_typeof(a.data->'current_position') = 'number'
        AND pos > 0 AND section_start >= a.started_at AND a.last_activity_at >= section_start
        AND (section_boundary IS NULL OR a.last_activity_at < section_boundary)
        AND EXISTS (SELECT FROM test_assignment_answers WHERE assignment_id = a.id
            AND section_id = current_id AND position = pos AND started_at IS NOT NULL)
    ) IS NOT TRUE THEN RETURN false; END IF;

    IF snapshot #>> '{test,data,schema_version}' = '2' THEN
        due := least(due, a.started_at + (snapshot #>> '{test,completion_period_days}')::integer * interval '24 hours');
    END IF;
    IF policy = 'hard' THEN expiry := least(expiry, due); END IF;
    IF expiry IS DISTINCT FROM a.expires_at OR a.started_at >= due
        OR (due IS NOT NULL AND policy <> 'hard' AND seconds IS NULL)
        OR (policy = 'require_full_time' AND expiry > due) THEN RETURN false; END IF;

    FOR section IN SELECT value FROM jsonb_array_elements(snapshot->'sections')
                   ORDER BY (value->>'sort_order')::int LOOP
        section_number := section_number + 1;
        IF (section->>'id')::uuid = current_id THEN
            found_current := true;
            finish_bound := section_end;
            IF section_end IS DISTINCT FROM section_start + (section->>'time_limit_seconds')::int * interval '1 second'
               OR section_start <> previous_end
               OR jsonb_array_length(coalesce(a.data->'sections','[]')) <> section_number - 1
            THEN RETURN false; END IF;
        ELSIF NOT found_current THEN
            -- Для пройденных разделов нужны фактические границы и причина.
            previous := a.data->'sections'->(section_number - 1);
            previous_deadline := previous_end + (section->>'time_limit_seconds')::int * interval '1 second';
            IF (previous - ARRAY['section_id','started_at','finished_at','finish_reason'] = '{}'
                AND lower(previous->>'section_id') = lower(section->>'id')
                AND previous->>'started_at' ~ timestamp_pattern AND previous->>'finished_at' ~ timestamp_pattern
                AND (previous->>'started_at')::timestamptz = previous_end
                AND (previous->>'finished_at')::timestamptz BETWEEN previous_end AND section_start
                AND CASE previous->>'finish_reason'
                    WHEN 'submitted' THEN previous_deadline IS NULL OR (previous->>'finished_at')::timestamptz < previous_deadline
                    WHEN 'timeout' THEN (previous->>'finished_at')::timestamptz = previous_deadline
                    ELSE false END
            ) IS NOT TRUE THEN RETURN false; END IF;
            previous_end := (previous->>'finished_at')::timestamptz;
        ELSE
            finish_bound := finish_bound + (section->>'time_limit_seconds')::int * interval '1 second';
        END IF;
        expected := CASE section->>'selection_mode'
            WHEN 'all' THEN jsonb_array_length(section->'items')
            WHEN 'random' THEN (section->>'selection_count')::integer END;
        IF expected IS NULL OR expected < 1 OR EXISTS (
            SELECT FROM jsonb_array_elements(section->'items') item
            WHERE (item->>'is_required')::boolean AND NOT EXISTS (
                SELECT FROM test_assignment_answers WHERE assignment_id = a.id AND item_id = (item->>'id')::uuid)
        ) THEN RETURN false; END IF;

        part_count := 0;
        prev_order := 0;
        FOR r IN
            SELECT b.*, item, item->'question' AS q
            FROM test_assignment_answers b JOIN jsonb_array_elements(section->'items') item
              ON (item->>'id')::uuid = b.item_id
            WHERE b.assignment_id = a.id AND b.section_id = (section->>'id')::uuid
            ORDER BY b.position
        LOOP
            total := total + 1;
            part_count := part_count + 1;
            IF (r.position = total AND r.data->>'schema_version' = '1'
                AND (r.item->>'question_id')::uuid = r.question_id AND (r.q->>'id')::uuid = r.question_id
                AND (r.item->>'question_revision')::bigint = r.question_revision
                AND (r.q->>'revision')::bigint = r.question_revision
                AND (r.item->>'effective_points')::numeric = r.max_score
                AND r.q #>> '{data,schema_version}' IN ('1','2')
                AND (section->>'order_mode' = 'random' OR
                    (section->>'order_mode' = 'sequential' AND (r.item->>'sort_order')::integer > prev_order))
                AND (r.started_at IS NULL OR CASE WHEN r.section_id = current_id THEN
                    r.started_at BETWEEN section_start AND a.last_activity_at
                    ELSE NOT found_current AND r.started_at BETWEEN (previous->>'started_at')::timestamptz AND previous_end END)
                AND (found_current OR previous_deadline IS NULL OR
                    ((r.started_at IS NULL OR r.started_at < previous_deadline)
                     AND (r.answered_at IS NULL OR r.answered_at < previous_deadline)))
                AND (r.answer IS NULL AND r.answered_at IS NULL OR
                    r.answer->>'schema_version' = '1' AND r.answered_at <= a.last_activity_at
                    AND (found_current OR r.answered_at <= previous_end)
                    AND r.is_correct IS NOT NULL AND r.score = CASE WHEN r.is_correct THEN r.max_score ELSE 0 END)
            ) IS NOT TRUE THEN RETURN false; END IF;
            prev_order := (r.item->>'sort_order')::integer;
            kind := r.q->>'type';
            options := r.q #> '{data,answers}';
            -- restoreOrder игнорирует только перенесённые в колонки поля.
            order_data := r.data - ARRAY['schema_version','attempts_used','answer_locked','question_deadline','time_expired'];
            answer_key := CASE kind
                WHEN 'multiple_choice' THEN 'option_id' WHEN 'multiple_response' THEN 'option_ids'
                WHEN 'order' THEN 'ordered_ids' WHEN 'match_item' THEN 'pairs'
                WHEN 'gap_fill' THEN 'text' WHEN 'numerical_fill_in_blank' THEN 'value' END;
            IF r.answer IS NOT NULL AND (answer_key IS NULL OR r.answer - 'schema_version' - answer_key <> '{}')
                THEN RETURN false; END IF;
            IF (CASE
                WHEN kind IN ('multiple_choice','multiple_response','order') THEN
                    order_data - 'option_ids' = '{}'
                    AND pg_temp.same_ids_013(r.data->'option_ids', options, NULL,
                        kind = 'order' OR coalesce((r.q #>> '{data,settings,shuffle_answers}')::boolean, false))
                    AND (r.answer IS NULL OR CASE kind
                        WHEN 'multiple_choice' THEN lower(r.data->>'option_ids')::jsonb ? lower(r.answer->>'option_id')
                        WHEN 'multiple_response' THEN jsonb_array_length(r.answer->'option_ids') > 0
                            AND jsonb_array_length(r.answer->'option_ids') <=
                                coalesce((r.q #>> '{data,settings,max_choices}')::int, jsonb_array_length(options))
                            AND lower(r.data->>'option_ids')::jsonb @> lower(r.answer->>'option_ids')::jsonb
                            AND (SELECT count(*) = count(DISTINCT lower(value)) FROM jsonb_array_elements_text(r.answer->'option_ids'))
                        ELSE pg_temp.same_ids_013(r.answer->'ordered_ids', options) END)
                WHEN kind = 'match_item' THEN order_data - 'left_ids' - 'right_ids' = '{}'
                    AND pg_temp.same_ids_013(r.data->'left_ids', options, 'left')
                    AND pg_temp.same_ids_013(r.data->'right_ids', options, 'right')
                    AND (r.answer IS NULL OR (jsonb_array_length(r.answer->'pairs') = jsonb_array_length(options)
                        AND NOT EXISTS (SELECT FROM jsonb_array_elements(r.answer->'pairs') pair
                            WHERE pair - 'left_id' - 'right_id' <> '{}')
                        AND pg_temp.same_ids_013(jsonb_path_query_array(r.answer,'$.pairs[*].left_id'), options, 'left')
                        AND pg_temp.same_ids_013(jsonb_path_query_array(r.answer,'$.pairs[*].right_id'), options, 'right')))
                WHEN kind = 'gap_fill' THEN order_data = '{}' AND (r.answer IS NULL OR
                    (jsonb_typeof(r.answer->'text') = 'string' AND r.answer->>'text' ~ '[^[:space:]]'))
                WHEN kind = 'numerical_fill_in_blank' THEN order_data = '{}' AND (r.answer IS NULL OR
                    (jsonb_typeof(r.answer->'value') = 'number' AND abs((r.answer->>'value')::numeric) < 1000000000
                        AND scale((r.answer->>'value')::numeric) <= 6))
                ELSE false END) IS NOT TRUE THEN RETURN false; END IF;
            IF kind = 'gap_fill' AND r.answer IS NOT NULL THEN
                extra_bytes := extra_bytes + greatest(0, octet_length(r.answer->>'text') -
                    (SELECT max(octet_length(opt->>'text')) FROM jsonb_array_elements(options) opt));
                IF extra_bytes > 4194304 THEN RETURN false; END IF;
            END IF;

            max_attempts := CASE WHEN ver = 3 THEN (r.item->>'effective_max_answer_attempts')::int
                WHEN r.q #>> '{data,schema_version}' = '1' THEN 1
                WHEN ver = 2 THEN (r.q #>> '{data,settings,max_attempts}')::int END;
            seconds := (r.q #>> '{data,settings,time_limit_seconds}')::int;
            deadline := (r.data->>'question_deadline')::timestamptz;
            used := (r.data->>'attempts_used')::int;
            locked := (r.data->>'answer_locked')::boolean;
            expired := (r.data->>'time_expired')::boolean;
            IF max_attempts = 1 OR r.started_at IS NULL THEN used := coalesce(used, 0); END IF;
            IF deadline IS NULL THEN expired := coalesce(expired, false); END IF;
            IF used = 0 AND NOT expired THEN locked := coalesce(locked, false); END IF;
            IF (max_attempts > 0 AND deadline IS NOT DISTINCT FROM r.started_at + seconds * interval '1 second'
                AND (NOT expired OR deadline IS NOT NULL)
                AND CASE WHEN r.section_id = current_id THEN
                    CASE WHEN expired THEN section_boundary IS NULL OR deadline < section_boundary
                        ELSE deadline IS NULL OR deadline > a.last_activity_at END
                    WHEN NOT found_current THEN expired = (deadline IS NOT NULL AND deadline <= previous_end
                        AND (previous_deadline IS NULL OR deadline < previous_deadline))
                    ELSE NOT expired END
                AND (deadline IS NULL OR (deadline > r.started_at AND (r.answered_at IS NULL OR r.answered_at < deadline)))
                AND (CASE WHEN max_attempts = 1 THEN used = 0
                    ELSE used BETWEEN 0 AND max_attempts AND (used > 0) = (r.answer IS NOT NULL) END)
                AND locked = (expired OR (used > 0 AND (r.is_correct OR used = max_attempts)))
            ) IS NOT TRUE OR expired IS NULL THEN RETURN false; END IF;
            IF r.section_id = current_id AND NOT expired THEN next_timer := least(next_timer, deadline); END IF;
            INSERT INTO issued_013 VALUES (r.id, max_attempts, used, locked, expired, deadline);
        END LOOP;
        IF expected <> part_count THEN RETURN false; END IF;
    END LOOP;
    IF NOT found_current OR total <> (SELECT count(*) FROM test_assignment_answers WHERE assignment_id = a.id)
        OR coalesce(least(expiry, finish_bound), a.last_activity_at)
            + (snapshot #>> '{test,result_validity_days}')::int * interval '24 hours' >= timestamptz '10000-01-01 00:00:00+00'
        OR a.next_timeout_at IS DISTINCT FROM next_timer THEN RETURN false; END IF;
    INSERT INTO active_013 VALUES (a.id, due);
    RETURN true;
EXCEPTION WHEN data_exception OR integrity_constraint_violation THEN
    RETURN false;
END;
$$;

DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(a.id::text, ', ' ORDER BY a.id) INTO bad
    FROM test_assignments a JOIN test_versions v ON v.id = a.test_version_id
    WHERE CASE WHEN a.status = 'in_progress' THEN NOT pg_temp.restore_active_013(a, v.data, v.source_revision)
        ELSE a.started_at IS NULL AND EXISTS (SELECT FROM test_assignment_answers b WHERE b.assignment_id = a.id) END;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION '013: невозможно однозначно восстановить назначения %', bad USING ERRCODE = '23514';
    END IF;
END;
$$;
DROP FUNCTION pg_temp.restore_active_013(test_assignments, jsonb, bigint);
DROP FUNCTION pg_temp.same_ids_013(jsonb, jsonb, text, boolean);

-- Убираем только обработчики UPDATE двух таблиц на время заполнения новых
-- колонок под блокировкой. Редакции, updated_at и старые документы не меняем.
DROP TRIGGER guard_assignment ON test_assignments;
DROP TRIGGER bump_revision ON test_assignments;
DROP TRIGGER set_updated_at ON test_assignments;
DROP TRIGGER guard_answer ON test_assignment_answers;
DROP TRIGGER bump_revision ON test_assignment_answers;

ALTER TABLE test_assignments RENAME CONSTRAINT test_assignments_check8 TO assignment_invalidation;
ALTER TABLE test_assignments
    DROP CONSTRAINT test_assignments_check7,
    ADD COLUMN attempts_started integer NOT NULL DEFAULT 0 CHECK (attempts_started >= 0),
    ADD COLUMN credited_attempt_id uuid,
    ADD COLUMN next_attempt_at timestamptz,
    ADD COLUMN effective_due_at timestamptz;

ALTER TABLE test_assignment_answers
    DROP CONSTRAINT test_assignment_answers_assignment_id_item_id_key,
    DROP CONSTRAINT test_assignment_answers_assignment_id_position_key,
    ADD COLUMN attempt_id uuid,
    ADD COLUMN section_position integer CHECK (section_position > 0),
    ADD COLUMN max_answer_attempts integer CHECK (max_answer_attempts > 0),
    ADD COLUMN attempts_used integer NOT NULL DEFAULT 0,
    ADD COLUMN answer_locked boolean NOT NULL DEFAULT false,
    ADD COLUMN question_deadline timestamptz,
    ADD COLUMN time_expired boolean NOT NULL DEFAULT false;

CREATE TABLE test_assignment_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    assignment_id uuid NOT NULL REFERENCES test_assignments(id),
    attempt_number integer NOT NULL CHECK (attempt_number > 0),
    status text NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress','completed','cancelled')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    started_at timestamptz NOT NULL,
    expires_at timestamptz,
    last_activity_at timestamptz,
    finished_at timestamptz,
    finish_reason text CHECK (finish_reason IN ('submitted','timeout','deadline','cancelled')),
    issued_count integer NOT NULL CHECK (issued_count >= 0),
    current_section_id uuid,
    current_position integer CHECK (current_position > 0),
    section_started_at timestamptz,
    section_deadline timestamptz,
    score numeric(18,4),
    max_score numeric(18,4) CHECK (max_score > 0 AND max_score <> 'NaN'),
    score_percent numeric(5,2) CHECK (score_percent BETWEEN 0 AND 100),
    is_passed boolean,
    is_diagnostic boolean,
    grade text,
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data) AND data->>'schema_version' = '1'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (assignment_id, attempt_number),
    UNIQUE (assignment_id, id),
    CHECK (started_at <= finished_at),
    CHECK (section_deadline IS NULL OR (section_started_at IS NOT NULL AND section_deadline > section_started_at)),
    CHECK ((current_position IS NULL) = (current_section_id IS NULL)),
    CHECK (status <> 'in_progress' OR (finished_at IS NULL AND finish_reason IS NULL)),
    CHECK (status <> 'cancelled' OR finish_reason IS NULL OR finish_reason = 'cancelled'),
    CHECK ((status = 'completed' AND finished_at IS NOT NULL AND finish_reason IS NOT NULL
            AND finish_reason <> 'cancelled' AND max_score IS NOT NULL AND score IS NOT NULL
            AND score BETWEEN 0 AND max_score AND score_percent IS NOT NULL
            AND is_diagnostic IS NOT DISTINCT FROM (is_passed IS NULL))
        OR (status <> 'completed' AND score IS NULL AND max_score IS NULL AND score_percent IS NULL
            AND is_passed IS NULL AND is_diagnostic IS NULL AND grade IS NULL))
);
COMMENT ON COLUMN test_assignment_attempts.issued_count IS 'Размер варианта при запуске. Позиции 1..issued_count фиксируются в той же транзакции.';
COMMENT ON COLUMN test_assignment_attempts.data IS 'Состояние и результаты разделов. legacy=true у единственной попытки из схемы 012.';
CREATE UNIQUE INDEX ix_test_attempts_active ON test_assignment_attempts(assignment_id) WHERE status = 'in_progress';

CREATE TABLE test_answer_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    assignment_answer_id uuid NOT NULL REFERENCES test_assignment_answers(id),
    sequence_number bigint NOT NULL CHECK (sequence_number > 0),
    attempt_number integer CHECK (attempt_number > 0),
    event_type text NOT NULL CHECK (event_type IN ('submitted','cleared','legacy')),
    answer jsonb CHECK (testing_document(answer)),
    is_correct boolean,
    score numeric(12,4) CHECK (score >= 0 AND score <> 'NaN'),
    answered_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (assignment_answer_id, sequence_number),
    CHECK (CASE event_type
        WHEN 'submitted' THEN answer IS NOT NULL AND is_correct IS NOT NULL AND score IS NOT NULL AND answered_at IS NOT NULL
        WHEN 'cleared' THEN answer IS NULL AND is_correct IS NULL AND coalesce(score, 0) = 0 AND attempt_number IS NULL
        WHEN 'legacy' THEN answer IS NOT NULL AND sequence_number = 1 AND attempt_number IS NULL
    END)
);
CREATE UNIQUE INDEX ix_test_answer_attempts_number ON test_answer_attempts(assignment_answer_id, attempt_number)
    WHERE attempt_number IS NOT NULL;

CREATE TABLE test_assignment_commands (
    assignment_id uuid NOT NULL REFERENCES test_assignments(id),
    request_id uuid NOT NULL,
    action text NOT NULL CHECK (action IN ('start','attempt','move','finish','next_attempt','finalize')),
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    attempt_id uuid,
    accepted_revision bigint NOT NULL CHECK (accepted_revision > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (assignment_id, request_id),
    FOREIGN KEY (assignment_id, attempt_id) REFERENCES test_assignment_attempts(assignment_id, id)
);

-- Все прежние поля остаются у назначения. Неизвестные сведения об уже
-- закрытых прохождениях не выводим из текущего банка или времени миграции.
INSERT INTO test_assignment_attempts(assignment_id, attempt_number, status, started_at, expires_at,
    last_activity_at, finished_at, finish_reason, issued_count, current_section_id, current_position,
    section_started_at, section_deadline, score, max_score, score_percent, is_passed, is_diagnostic, grade, data)
SELECT a.id, 1, a.status, a.started_at, a.expires_at, a.last_activity_at, a.finished_at, a.finish_reason,
    (SELECT count(*) FROM test_assignment_answers b WHERE b.assignment_id = a.id),
    CASE WHEN a.status = 'in_progress' THEN (a.data->>'current_section_id')::uuid END,
    CASE WHEN a.status = 'in_progress' THEN (a.data->>'current_position')::integer END,
    CASE WHEN a.status = 'in_progress' THEN (a.data->>'section_started_at')::timestamptz END,
    CASE WHEN a.status = 'in_progress' THEN (a.data->>'section_deadline')::timestamptz END,
    a.score, CASE WHEN a.status = 'completed' THEN a.max_score END, a.score_percent, a.is_passed,
    CASE WHEN a.status = 'completed' THEN false END, a.grade,
    jsonb_build_object('schema_version', 1, 'legacy', true)
        || CASE WHEN a.status = 'in_progress' AND a.data ? 'sections'
                THEN jsonb_build_object('sections', a.data->'sections') ELSE '{}'::jsonb END
FROM test_assignments a WHERE a.started_at IS NOT NULL;

UPDATE test_assignments a SET attempts_started = 1,
    credited_attempt_id = CASE WHEN a.status = 'completed' THEN p.id END,
    effective_due_at = CASE WHEN a.status = 'in_progress' THEN old.effective_due_at ELSE a.due_at END
FROM test_assignment_attempts p LEFT JOIN active_013 old USING (assignment_id)
WHERE a.id = p.assignment_id;

WITH positions AS (
    SELECT id, assignment_id, row_number() OVER (PARTITION BY assignment_id, section_id ORDER BY position) AS pos
    FROM test_assignment_answers
)
UPDATE test_assignment_answers b SET attempt_id = p.id, section_position = n.pos,
    max_answer_attempts = coalesce(old.max_attempts, CASE WHEN v.data->>'schema_version' = '1' THEN 1 END),
    attempts_used = coalesce(old.used, 0), answer_locked = coalesce(old.locked, false),
    time_expired = coalesce(old.expired, false), question_deadline = old.deadline
FROM positions n JOIN test_assignment_attempts p USING (assignment_id)
JOIN test_assignments a ON a.id = p.assignment_id JOIN test_versions v ON v.id = a.test_version_id
LEFT JOIN issued_013 old ON old.answer_id = n.id
WHERE b.id = n.id;

INSERT INTO test_answer_attempts(assignment_answer_id, sequence_number, event_type, answer, is_correct, score, answered_at)
SELECT id, 1, 'legacy', answer, is_correct, score, answered_at FROM test_assignment_answers WHERE answer IS NOT NULL;

ALTER TABLE test_assignments
    ADD CONSTRAINT assignment_credit_fk FOREIGN KEY (id, credited_attempt_id)
        REFERENCES test_assignment_attempts(assignment_id, id),
    ADD CONSTRAINT assignment_started CHECK ((started_at IS NULL) = (attempts_started = 0)),
    ADD CONSTRAINT assignment_next CHECK (next_attempt_at IS NULL OR status = 'in_progress'),
    ADD CONSTRAINT assignment_result CHECK (
        (status = 'completed' AND credited_attempt_id IS NOT NULL AND finished_at IS NOT NULL AND score IS NOT NULL
            AND max_score IS NOT NULL AND score_percent IS NOT NULL
            AND finish_reason IS NOT NULL AND finish_reason <> 'cancelled')
        OR (status <> 'completed' AND score IS NULL AND score_percent IS NULL AND is_passed IS NULL
            AND grade IS NULL AND valid_until IS NULL));
COMMENT ON COLUMN test_assignments.data IS 'Сведения назначения, включая исходный документ до миграции 013.';

ALTER TABLE test_assignment_answers
    ALTER COLUMN attempt_id SET NOT NULL,
    ALTER COLUMN section_position SET NOT NULL,
    ADD FOREIGN KEY (assignment_id, attempt_id) REFERENCES test_assignment_attempts(assignment_id, id),
    ADD UNIQUE (attempt_id, item_id),
    ADD UNIQUE (attempt_id, position),
    ADD UNIQUE (attempt_id, section_id, section_position),
    ADD CONSTRAINT answer_attempts_limit CHECK (attempts_used >= 0 AND attempts_used <= max_answer_attempts),
    ADD CONSTRAINT answer_timer CHECK (question_deadline IS NULL OR (started_at IS NOT NULL AND question_deadline > started_at)),
    ADD CONSTRAINT answer_expired CHECK (NOT time_expired OR (answer_locked AND question_deadline IS NOT NULL));
CREATE INDEX ix_test_answers_deadline ON test_assignment_answers(attempt_id, question_deadline)
    WHERE question_deadline IS NOT NULL AND NOT time_expired;

DO $$
BEGIN
    IF (SELECT count(*) FROM test_assignment_attempts) <> (SELECT count(started_at) FROM test_assignments)
       OR (SELECT coalesce(sum(issued_count), 0) FROM test_assignment_attempts) <>
            (SELECT count(*) FROM test_assignment_answers)
       OR (SELECT count(*) FROM test_answer_attempts) <> (SELECT count(answer) FROM test_assignment_answers)
       OR EXISTS (SELECT FROM test_assignment_attempts p JOIN test_assignments a ON p.assignment_id = a.id
            WHERE a.status <> p.status OR a.attempts_started <> 1 OR a.started_at <> p.started_at
               OR (a.status = 'completed' AND (a.credited_attempt_id, a.score, a.max_score, a.score_percent, a.is_passed, a.grade)
                   IS DISTINCT FROM (p.id, p.score, p.max_score, p.score_percent, p.is_passed, p.grade)))
    THEN RAISE EXCEPTION '013: неполный перенос истории прохождений'; END IF;
END;
$$;

CREATE OR REPLACE FUNCTION guard_test_assignment() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'assigned' OR NEW.effective_due_at IS NOT NULL THEN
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

    IF OLD.started_at IS NOT NULL AND NEW.time_limit_seconds IS DISTINCT FROM OLD.time_limit_seconds THEN
        RAISE EXCEPTION 'Лимит времени нельзя изменить после запуска' USING ERRCODE = '23514';
    END IF;
    IF OLD.status = 'assigned' AND NEW.status = 'in_progress' THEN
        SELECT fullname, position_id, position_name, position_parent_id, position_parent_name, org_id, org_name
        INTO STRICT NEW.collaborator_fullname, NEW.position_id, NEW.position_name,
            NEW.subdivision_id, NEW.subdivision_name, NEW.org_id, NEW.org_name
        FROM v_collaborators WHERE id = NEW.collaborator_id;
    ELSIF (NEW.started_at, NEW.effective_due_at, NEW.collaborator_fullname, NEW.position_id, NEW.position_name,
           NEW.subdivision_id, NEW.subdivision_name, NEW.org_id, NEW.org_name)
        IS DISTINCT FROM
          (OLD.started_at, OLD.effective_due_at, OLD.collaborator_fullname, OLD.position_id, OLD.position_name,
           OLD.subdivision_id, OLD.subdivision_name, OLD.org_id, OLD.org_name) THEN
        RAISE EXCEPTION 'Момент запуска, срок и кадровый снимок неизменяемы' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER guard_assignment BEFORE INSERT OR UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION guard_test_assignment();
CREATE TRIGGER bump_revision BEFORE UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Порядок блокировок приложения: назначение, попытки по номеру,
-- выданные вопросы по позиции. Нумерацию сериализует строка назначения.
CREATE FUNCTION guard_test_attempt() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    previous test_assignment_attempts;
BEGIN
    PERFORM 1 FROM test_assignments WHERE id = NEW.assignment_id AND status = 'in_progress' FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Назначение не открыто для прохождения' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'INSERT' THEN
        SELECT * INTO previous FROM test_assignment_attempts
        WHERE assignment_id = NEW.assignment_id ORDER BY attempt_number DESC LIMIT 1;
        IF NEW.status <> 'in_progress' OR NEW.issued_count < 1 OR NEW.data ? 'legacy'
            OR NEW.attempt_number <> coalesce(previous.attempt_number, 0)::bigint + 1
            OR previous.status <> 'completed' OR previous.data ? 'legacy'
            OR NEW.started_at < previous.finished_at THEN
            RAISE EXCEPTION 'Недопустимый запуск попытки' USING ERRCODE = '23514';
        END IF;
    ELSIF OLD.status <> 'in_progress' OR
         (NEW.id, NEW.assignment_id, NEW.attempt_number, NEW.started_at, NEW.expires_at,
          NEW.issued_count, NEW.created_at, NEW.data->'legacy') IS DISTINCT FROM
         (OLD.id, OLD.assignment_id, OLD.attempt_number, OLD.started_at, OLD.expires_at,
          OLD.issued_count, OLD.created_at, OLD.data->'legacy') THEN
        RAISE EXCEPTION 'Нельзя изменить запуск или закрытую попытку' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER guard_attempt BEFORE INSERT OR UPDATE ON test_assignment_attempts
    FOR EACH ROW EXECUTE FUNCTION guard_test_attempt();
CREATE TRIGGER bump_revision BEFORE UPDATE ON test_assignment_attempts
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON test_assignment_attempts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER prevent_delete BEFORE DELETE ON test_assignment_attempts
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignment_attempts
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

-- Внутри транзакции сначала можно закрыть попытку и лишь затем обновить
-- корень. В конце проверяем фактические строки, а не промежуточные NEW.
CREATE FUNCTION check_assignment_attempts() RETURNS trigger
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
CREATE CONSTRAINT TRIGGER check_assignment AFTER INSERT OR UPDATE ON test_assignments
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_assignment_attempts();
CREATE CONSTRAINT TRIGGER check_attempt AFTER INSERT OR UPDATE OF status, current_section_id, current_position ON test_assignment_attempts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_assignment_attempts();

CREATE OR REPLACE FUNCTION guard_test_answer() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    size integer;
BEGIN
    IF TG_OP = 'UPDATE' AND (
        (NEW.id, NEW.assignment_id, NEW.attempt_id, NEW.question_id, NEW.question_revision, NEW.section_id,
         NEW.item_id, NEW.position, NEW.section_position, NEW.max_score, NEW.max_answer_attempts, NEW.data)
        IS DISTINCT FROM
        (OLD.id, OLD.assignment_id, OLD.attempt_id, OLD.question_id, OLD.question_revision, OLD.section_id,
         OLD.item_id, OLD.position, OLD.section_position, OLD.max_score, OLD.max_answer_attempts, OLD.data)
        OR (OLD.started_at IS NOT NULL AND (NEW.started_at, NEW.question_deadline)
            IS DISTINCT FROM (OLD.started_at, OLD.question_deadline))
        OR (OLD.time_expired AND NOT NEW.time_expired)
        OR NEW.attempts_used < OLD.attempts_used OR NEW.attempts_used > OLD.attempts_used::bigint + 1
        OR (OLD.answer_locked AND (NOT NEW.answer_locked OR
            (NEW.answer, NEW.answered_at, NEW.attempts_used, NEW.is_correct, coalesce(NEW.score,0))
            IS DISTINCT FROM (OLD.answer, OLD.answered_at, OLD.attempts_used, OLD.is_correct, coalesce(OLD.score,0))))
    ) THEN
        RAISE EXCEPTION 'Нельзя изменить выданный вариант или закрытый ответ' USING ERRCODE = '23514';
    END IF;
    PERFORM 1 FROM test_assignments WHERE id = NEW.assignment_id AND status = 'in_progress' FOR UPDATE;
    IF FOUND THEN
        SELECT issued_count INTO size FROM test_assignment_attempts
        WHERE assignment_id = NEW.assignment_id AND id = NEW.attempt_id AND status = 'in_progress' FOR UPDATE;
    END IF;
    IF size IS NULL OR NEW.max_answer_attempts IS NULL OR NEW.position > size OR NEW.section_position > size THEN
        RAISE EXCEPTION 'Вопрос не принадлежит активному варианту' USING ERRCODE = '23514';
    END IF;
    IF (NEW.answer IS NULL) <> (NEW.answered_at IS NULL)
        OR (NEW.answer IS NOT NULL AND (NEW.score IS NULL OR NEW.is_correct IS NULL))
        OR (NEW.max_answer_attempts = 1 AND NEW.attempts_used <> 0)
        OR (NEW.max_answer_attempts > 1 AND ((NEW.attempts_used > 0) <> (NEW.answer IS NOT NULL)
            OR (TG_OP = 'INSERT' AND NEW.attempts_used > 1)
            OR (TG_OP = 'UPDATE' AND NEW.attempts_used = OLD.attempts_used AND
                (NEW.answer, NEW.answered_at) IS DISTINCT FROM (OLD.answer, OLD.answered_at))
            OR ((NEW.is_correct OR NEW.attempts_used = NEW.max_answer_attempts) AND NOT NEW.answer_locked))) THEN
        RAISE EXCEPTION 'Несогласованное состояние ответа' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER guard_answer BEFORE INSERT OR UPDATE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION guard_test_answer();
CREATE TRIGGER bump_revision BEFORE UPDATE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION testing_revision();

-- Запись истории следует за обновлением ответа и предшествует закрытию
-- попытки. Для однократного режима номер расходуемой попытки всегда NULL.
CREATE FUNCTION guard_answer_event() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    b test_assignment_answers;
    last_event test_answer_attempts;
BEGIN
    SELECT r.* INTO b FROM test_assignment_answers r
    JOIN test_assignment_attempts p ON p.id = r.attempt_id
    JOIN test_assignments a ON a.id = p.assignment_id
    WHERE r.id = NEW.assignment_answer_id AND p.status = 'in_progress' AND a.status = 'in_progress'
    FOR UPDATE OF a, p, r;
    IF NOT FOUND OR NEW.event_type = 'legacy' THEN
        RAISE EXCEPTION 'История закрыта для записи' USING ERRCODE = '23514';
    END IF;
    SELECT * INTO last_event FROM test_answer_attempts WHERE assignment_answer_id = b.id
        ORDER BY sequence_number DESC LIMIT 1;
    IF NEW.sequence_number <> coalesce(last_event.sequence_number, 0) + 1
        OR NEW.attempt_number IS DISTINCT FROM (CASE WHEN b.max_answer_attempts > 1 THEN b.attempts_used END)
        OR (NEW.answer, NEW.is_correct, coalesce(NEW.score,0)) IS DISTINCT FROM (b.answer, b.is_correct, coalesce(b.score,0))
        OR (NEW.event_type = 'submitted' AND NEW.answered_at IS DISTINCT FROM b.answered_at)
        OR (NEW.event_type = 'cleared' AND last_event.answer IS NULL)
        OR (NEW.event_type = 'submitted' AND (NEW.answer, NEW.answered_at, NEW.attempt_number)
            IS NOT DISTINCT FROM (last_event.answer, last_event.answered_at, last_event.attempt_number))
    THEN RAISE EXCEPTION 'Событие не соответствует принятому ответу' USING ERRCODE = '23514'; END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER guard_event BEFORE INSERT ON test_answer_attempts
    FOR EACH ROW EXECUTE FUNCTION guard_answer_event();

CREATE FUNCTION check_current_answer() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    b test_assignment_answers;
    e test_answer_attempts;
BEGIN
    SELECT * INTO STRICT b FROM test_assignment_answers WHERE id = NEW.id;
    SELECT * INTO e FROM test_answer_attempts WHERE assignment_answer_id = b.id
        ORDER BY sequence_number DESC LIMIT 1;
    IF NOT FOUND OR (b.answer, b.is_correct, coalesce(b.score,0)) IS DISTINCT FROM (e.answer, e.is_correct, coalesce(e.score,0))
        OR (b.answer IS NOT NULL AND b.answered_at IS DISTINCT FROM e.answered_at)
        OR (e.event_type <> 'legacy' AND b.attempts_used <> coalesce(e.attempt_number,0))
    THEN RAISE EXCEPTION 'Нет записи принятого ответа в истории' USING ERRCODE = '23514'; END IF;
    RETURN NULL;
END;
$$;
CREATE CONSTRAINT TRIGGER check_inserted_answer AFTER INSERT ON test_assignment_answers
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.answer IS NOT NULL)
    EXECUTE FUNCTION check_current_answer();
CREATE CONSTRAINT TRIGGER check_changed_answer AFTER UPDATE ON test_assignment_answers
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
    WHEN ((NEW.answer, NEW.answered_at, NEW.attempts_used, NEW.is_correct, coalesce(NEW.score,0))
        IS DISTINCT FROM (OLD.answer, OLD.answered_at, OLD.attempts_used, OLD.is_correct, coalesce(OLD.score,0)))
    EXECUTE FUNCTION check_current_answer();

CREATE TRIGGER protect_history BEFORE UPDATE OR DELETE ON test_answer_attempts
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_answer_attempts
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER protect_commands BEFORE UPDATE OR DELETE ON test_assignment_commands
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignment_commands
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

CREATE OR REPLACE VIEW v_test_assignments AS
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
    a.invalidation_reason, a.revision, a.created_at, a.updated_at,
    a.attempts_started, active.id AS active_attempt_id, active.attempt_number AS active_attempt_number,
    a.credited_attempt_id, credit.attempt_number AS credited_attempt_number, a.next_attempt_at, a.effective_due_at
FROM test_assignments a
JOIN test_versions v ON v.id = a.test_version_id
LEFT JOIN v_collaborators c ON c.id = a.collaborator_id AND a.started_at IS NULL
LEFT JOIN test_assignment_attempts active ON active.assignment_id = a.id AND active.status = 'in_progress'
LEFT JOIN test_assignment_attempts credit ON credit.id = a.credited_attempt_id;

-- Сохраняем прежний порядок колонок результата. Длительность исключает
-- другие прохождения и интервалы ожидания до окончательного завершения.
CREATE OR REPLACE VIEW v_test_results AS
SELECT a.id, a.collaborator_id, a.collaborator_fullname, a.position_id, a.position_name,
    a.subdivision_id, a.subdivision_name, a.org_id, a.org_name, a.test_id, a.test_name,
    a.test_version_id, a.version, a.source_type, a.source_id, a.source_item_id, a.creation_method,
    a.assigned_by, a.assignment_key, a.status, a.assigned_at, a.available_from, a.due_at,
    a.time_limit_seconds, a.started_at, a.expires_at, a.next_timeout_at, a.last_activity_at,
    a.finished_at, p.finish_reason, p.score, p.max_score, p.score_percent, p.is_passed, p.grade,
    a.valid_until, a.is_invalidated, a.invalidated_at, a.invalidated_by, a.invalidation_reason,
    a.revision, a.created_at, a.updated_at, extract(epoch FROM p.finished_at - p.started_at) AS duration_seconds,
    (a.valid_until IS NULL OR a.valid_until > now()) AS is_current,
    a.attempts_started, a.credited_attempt_id, a.credited_attempt_number, p.is_diagnostic
FROM v_test_assignments a JOIN test_assignment_attempts p ON p.id = a.credited_attempt_id
WHERE a.status = 'completed' AND a.invalidated_at IS NULL;

CREATE VIEW v_test_assignment_attempts AS
SELECT p.id, p.assignment_id, p.attempt_number, p.status, p.revision, p.started_at,
    p.expires_at, p.last_activity_at, p.finished_at, p.finish_reason,
    p.score, p.max_score, p.score_percent, p.is_passed, p.is_diagnostic, p.grade,
    p.id IS NOT DISTINCT FROM a.credited_attempt_id AS is_credited
FROM test_assignment_attempts p JOIN test_assignments a ON a.id = p.assignment_id;

CREATE OR REPLACE VIEW v_test_question_statistics AS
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
    FROM test_assignment_answers a JOIN test_assignments t ON t.credited_attempt_id = a.attempt_id
    WHERE t.status = 'completed' AND t.invalidated_at IS NULL
    GROUP BY a.question_id, a.question_revision
) counts;
