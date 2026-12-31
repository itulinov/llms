-- Оргструктура и сотрудники: аналог каталогов WebSoft HCM на PostgreSQL.
--
-- Ключи, ссылки, статусы и даты — колонками; остальное — в data jsonb.
-- id — uuid v4 из gen_random_uuid() (формат uuidgen). id WebSoft сюда не
-- переносятся: соответствие id WebSoft и uuid хранится в websoft_ids.
--
-- Индексы — только на ссылках, по которым идут частые выборки. PostgreSQL
-- не индексирует внешние ключи сам.

CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;


-- Организация — корень структуры.
-- data: postal_address, phone, fax, essentials[] (inn, kpp, ogrn, адреса,
-- director, chief_accountant, bank_account[]), custom {}.
CREATE TABLE orgs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code        text,
    name        text NOT NULL,
    disp_name   text,
    data        jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);


-- Центр затрат, дерево через parent_id.
CREATE TABLE cost_centers (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code        text,
    name        text NOT NULL,
    parent_id   uuid REFERENCES cost_centers,
    is_active   boolean NOT NULL DEFAULT true,
    data        jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);


-- Подразделение. Дерево через parent_id; у корневого parent_id пуст,
-- над ним стоит организация (org_id есть у каждого узла).
-- data: comment, desc, custom {}.
CREATE TABLE subdivisions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code            text,
    name            text NOT NULL,
    org_id          uuid NOT NULL REFERENCES orgs,
    parent_id       uuid REFERENCES subdivisions,
    status          text NOT NULL DEFAULT 'active'
        CHECK ( status IN ( 'active', 'plan', 'project', 'close', 'cancel' ) ),
    is_disbanded    boolean NOT NULL DEFAULT false,
    formed_date     date,
    disbanded_date  date,
    cost_center_id  uuid REFERENCES cost_centers,
    data            jsonb NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ON subdivisions ( parent_id );

-- Снимки названий остаются неизменными при переименованиях и новых переносах.
CREATE TABLE subdivision_transfer_history (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    subdivision_id  uuid NOT NULL REFERENCES subdivisions,
    old_org_id      uuid NOT NULL,
    old_org_name    text NOT NULL,
    new_org_id      uuid NOT NULL,
    new_org_name    text NOT NULL,
    old_parent_id   uuid,
    old_parent_name text,
    new_parent_id   uuid,
    new_parent_name text,
    transferred_at  timestamptz NOT NULL DEFAULT statement_timestamp(),
    actor_login     text NOT NULL
);

CREATE INDEX ON subdivision_transfer_history (subdivision_id, id DESC);



-- Тип руководителя: main — непосредственный, остальные — функциональные.
-- В WebSoft ссылки на тип идут по id — при импорте сопоставляются через
-- websoft_ids.
CREATE TABLE boss_types (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code        text UNIQUE,
    name        text NOT NULL,
    data        jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);


-- Типовая должность — справочник «должность как понятие».
-- data: вилка окладов, грейды, уровни, custom {}.
CREATE TABLE position_commons (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code        text,
    name        text NOT NULL,
    status      text NOT NULL DEFAULT 'active'
        CHECK ( status IN ( 'active', 'archive', 'plan' ) ),
    data        jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);


-- Сотрудник. Должностей может быть несколько — они в positions;
-- main_position_id — основная из них (в WebSoft collaborator.position_id),
-- ключ на неё добавлен после positions (см. v_collaborators).
-- data: phone, mobile_phone, snils, pict_url, custom {} (custom_elems
-- WebSoft: массив пар name/value превращается в объект).
CREATE TABLE collaborators (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code            text,
    login           text,
    lastname        text NOT NULL,
    firstname       text,
    middlename      text,
    fullname        text GENERATED ALWAYS AS (
        lastname
        || coalesce( ' ' || firstname, '' )
        || coalesce( ' ' || middlename, '' )
    ) STORED,
    email           text,
    sex             text,
    birth_date      date,
    hire_date       date,
    dismiss_date    date,
    is_dismiss      boolean NOT NULL DEFAULT false,
    cost_center_id  uuid REFERENCES cost_centers,
    main_position_id  uuid,
    data            jsonb NOT NULL DEFAULT '{}',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);


CREATE UNIQUE INDEX collaborators_login_lower_idx ON collaborators (lower(login COLLATE pg_catalog.pg_c_utf8));

-- Должность — штатная единица в подразделении, занятая одним
-- сотрудником или вакантная. Не удаляется (триггер forbid_delete):
-- должность закрывают статусом, сотрудника открепляют, а прежние
-- закрепления остаются в collaborator_position_history.
-- assignment_start_date — с какой даты занята текущим сотрудником,
-- assignment_finish_date — с какой даты вакантна. Ставятся вместе со
-- сменой collaborator_id; без даты берётся current_date.
-- start_date / finish_date — срок жизни штатной единицы.
-- data: custom {}.
CREATE TABLE positions (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code                text,
    name                text NOT NULL,
    subdivision_id      uuid NOT NULL REFERENCES subdivisions,
    collaborator_id     uuid REFERENCES collaborators,
    position_common_id  uuid REFERENCES position_commons,
    is_boss             boolean NOT NULL DEFAULT false,
    status              text NOT NULL DEFAULT 'active'
        CHECK ( status IN ( 'active', 'plan', 'project', 'close', 'cancel' ) ),
    start_date          date,
    finish_date         date,
    assignment_start_date   date,
    assignment_finish_date  date,
    data                jsonb NOT NULL DEFAULT '{}',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE ( id, collaborator_id )
);

CREATE INDEX ON positions ( subdivision_id );
CREATE INDEX ON positions ( collaborator_id );

-- Составной ключ: основная должность принадлежит этому же сотруднику.
ALTER TABLE collaborators
    ADD FOREIGN KEY ( main_position_id, id )
        REFERENCES positions ( id, collaborator_id );


-- Руководитель объекта: сотрудника, подразделения, организации или
-- центра затрат — заполнена ровно одна из четырёх ссылок.
-- В WebSoft это массив func_managers внутри карточки объекта.
CREATE TABLE func_managers (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id        uuid NOT NULL REFERENCES collaborators,
    boss_type_id     uuid REFERENCES boss_types,
    collaborator_id  uuid REFERENCES collaborators ON DELETE CASCADE,
    subdivision_id   uuid REFERENCES subdivisions ON DELETE CASCADE,
    org_id           uuid REFERENCES orgs ON DELETE CASCADE,
    cost_center_id   uuid REFERENCES cost_centers ON DELETE CASCADE,
    is_native        boolean NOT NULL DEFAULT false,
    start_date       date,
    end_date         date,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ( num_nonnulls(
        collaborator_id, subdivision_id, org_id, cost_center_id ) = 1 )
);

CREATE INDEX ON func_managers ( person_id );
CREATE INDEX ON func_managers ( subdivision_id );
CREATE INDEX ON func_managers ( collaborator_id );


-- История закреплений (change_logs в WebSoft): прикрепление,
-- открепление, смена основной должности; пишется триггерами. Названия —
-- снимок на дату события, поэтому хранятся тут же; на должность внешнего
-- ключа нет: в WebSoft старые должности могли быть удалены.
-- date — кадровая дата события, created_at — время записи (из
-- clock_timestamp(), а не времени начала транзакции). Порядок событий —
-- по event_seq: время может совпасть, id — uuid.
CREATE TABLE collaborator_position_history (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    collaborator_id   uuid NOT NULL REFERENCES collaborators,
    event_type        text NOT NULL
        CHECK ( event_type IN (
            'assigned', 'unassigned', 'main_set', 'main_unset' ) ),
    date              date NOT NULL,
    position_id       uuid,
    position_name     text,
    subdivision_id    uuid,
    subdivision_name  text,
    org_id            uuid,
    org_name          text,
    comment           text,
    created_at        timestamptz NOT NULL DEFAULT clock_timestamp(),
    event_seq         bigint GENERATED ALWAYS AS IDENTITY
);

CREATE INDEX ON collaborator_position_history ( collaborator_id );
CREATE INDEX ON collaborator_position_history ( position_id );


-- Состояния сотрудника: отпуск, больничный и т. п. (history_states).
-- state — значение настраиваемого справочника, в WebSoft это текст.
CREATE TABLE collaborator_states (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    collaborator_id  uuid NOT NULL
        REFERENCES collaborators ON DELETE CASCADE,
    state            text NOT NULL,
    start_date       date NOT NULL,
    finish_date      date,
    comment          text
);

CREATE INDEX ON collaborator_states ( collaborator_id );


-- Снимки логинов на момент операции. Для старых записей автор неизвестен.
ALTER TABLE orgs ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE subdivisions ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE collaborators ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE positions ADD COLUMN created_by text, ADD COLUMN updated_by text;

CREATE FUNCTION set_card_authors() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_by := NULLIF(current_setting('lms.actor_login', true), '');
    IF TG_OP = 'INSERT' THEN
        NEW.created_by := NEW.updated_by;
    ELSE
        NEW.created_by := OLD.created_by;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON orgs
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON subdivisions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON collaborators
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON positions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();

ALTER TABLE position_commons ADD COLUMN created_by text, ADD COLUMN updated_by text;

CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON position_commons
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();

CREATE TRIGGER set_updated_at BEFORE UPDATE ON orgs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON cost_centers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON subdivisions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON boss_types
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON position_commons
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON collaborators
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON positions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON func_managers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();


-- Запись события со снимком названий должности, подразделения и
-- организации.
CREATE FUNCTION log_position_event(
    p_event_type       text,
    p_collaborator_id  uuid,
    p_position         positions,
    p_date             date
) RETURNS void
LANGUAGE sql AS $$
    INSERT INTO collaborator_position_history (
        collaborator_id,
        event_type,
        date,
        position_id,
        position_name,
        subdivision_id,
        subdivision_name,
        org_id,
        org_name
    )
    SELECT
        p_collaborator_id,
        p_event_type,
        p_date,
        p_position.id,
        p_position.name,
        s.id,
        s.name,
        o.id,
        o.name
    FROM subdivisions s
    JOIN orgs o ON o.id = s.org_id
    WHERE s.id = p_position.subdivision_id;
$$;


-- Физическое удаление запрещено: должность закрывают статусом, сотрудника
-- открепляют.
CREATE FUNCTION forbid_delete() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Удаление из % запрещено', TG_TABLE_NAME;
END;
$$;


-- Смена collaborator_id: открепление прежнего сотрудника и прикрепление
-- нового, с датами из assignment_*_date, если их поменяли в том же
-- запросе. Даты занятой должности без смены сотрудника не меняются —
-- иначе они разойдутся с историей.
CREATE FUNCTION positions_assignment() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    old_collaborator_id  uuid;
    old_start_date       date;
    old_finish_date      date;
    assign_date          date := current_date;
    unassign_date        date := current_date;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        old_collaborator_id := OLD.collaborator_id;
        old_start_date := OLD.assignment_start_date;
        old_finish_date := OLD.assignment_finish_date;
    END IF;

    IF NEW.collaborator_id IS NOT DISTINCT FROM old_collaborator_id THEN
        IF NEW.collaborator_id IS NOT NULL AND (
            NEW.assignment_start_date IS DISTINCT FROM old_start_date
            OR NEW.assignment_finish_date IS DISTINCT FROM old_finish_date
        ) THEN
            RAISE EXCEPTION
                'Даты закрепления меняются только вместе с сотрудником';
        END IF;

        RETURN NEW;
    END IF;

    IF NEW.assignment_start_date IS DISTINCT FROM old_start_date THEN
        assign_date := coalesce( NEW.assignment_start_date, current_date );
    END IF;

    IF NEW.assignment_finish_date IS DISTINCT FROM old_finish_date THEN
        unassign_date := coalesce( NEW.assignment_finish_date, current_date );
    END IF;

    IF old_collaborator_id IS NOT NULL THEN
        PERFORM log_position_event(
            'unassigned', old_collaborator_id, OLD, unassign_date );

        -- До записи строки: пока должность за прежним сотрудником, ключ
        -- main_position_id ещё действителен, а снимок для main_unset —
        -- прежний.
        UPDATE collaborators
        SET main_position_id = NULL
        WHERE id = old_collaborator_id
            AND main_position_id = OLD.id;
    END IF;

    IF NEW.collaborator_id IS NULL THEN
        NEW.assignment_start_date := NULL;
        NEW.assignment_finish_date := unassign_date;
        RETURN NEW;
    END IF;

    NEW.assignment_start_date := assign_date;
    NEW.assignment_finish_date := NULL;
    PERFORM log_position_event(
        'assigned', NEW.collaborator_id, NEW, assign_date );

    RETURN NEW;
END;
$$;


-- Единственная должность сотрудника без основной становится основной.
-- AFTER: составной ключ проверяет уже записанную строку должности.
CREATE FUNCTION positions_set_main() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.collaborator_id IS NULL THEN
        RETURN NULL;
    END IF;

    IF TG_OP = 'UPDATE'
        AND NEW.collaborator_id IS NOT DISTINCT FROM OLD.collaborator_id
    THEN
        RETURN NULL;
    END IF;

    UPDATE collaborators c
    SET main_position_id = NEW.id
    WHERE c.id = NEW.collaborator_id
        AND c.main_position_id IS NULL
        AND (
            SELECT count(*) FROM positions p
            WHERE p.collaborator_id = c.id
        ) = 1;

    RETURN NULL;
END;
$$;


-- Смена основной должности: main_unset по прежней, main_set по новой.
CREATE FUNCTION collaborators_main_position_log() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    pos  positions;
BEGIN
    IF OLD.main_position_id IS NOT NULL THEN
        SELECT * INTO pos FROM positions WHERE id = OLD.main_position_id;
        PERFORM log_position_event( 'main_unset', NEW.id, pos, current_date );
    END IF;

    IF NEW.main_position_id IS NOT NULL THEN
        SELECT * INTO pos FROM positions WHERE id = NEW.main_position_id;
        PERFORM log_position_event( 'main_set', NEW.id, pos, current_date );
    END IF;

    RETURN NULL;
END;
$$;


CREATE TRIGGER forbid_delete BEFORE DELETE ON positions
    FOR EACH ROW EXECUTE FUNCTION forbid_delete();
CREATE TRIGGER positions_assignment BEFORE INSERT OR UPDATE ON positions
    FOR EACH ROW EXECUTE FUNCTION positions_assignment();
CREATE TRIGGER positions_set_main
    AFTER INSERT OR UPDATE OF collaborator_id ON positions
    FOR EACH ROW EXECUTE FUNCTION positions_set_main();
CREATE TRIGGER main_position_log
    AFTER UPDATE OF main_position_id ON collaborators
    FOR EACH ROW
    WHEN ( OLD.main_position_id IS DISTINCT FROM NEW.main_position_id )
    EXECUTE FUNCTION collaborators_main_position_log();


-- Соответствие id WebSoft и uuid LMS. Импорт идёт только через неё:
-- сначала INSERT ... ON CONFLICT DO NOTHING, затем берётся id — повторный
-- импорт той же записи получает тот же uuid. id WebSoft уникальны во
-- всех каталогах, поэтому ключ — один websoft_id.
-- catalog — имя таблицы LMS (collaborators, subdivisions, ...); внешнего
-- ключа на целевую таблицу нет, он зависел бы от catalog.
--
--   INSERT INTO websoft_ids ( websoft_id, catalog )
--   VALUES ( :websoft_id, 'collaborators' )
--   ON CONFLICT DO NOTHING;
--
--   SELECT id FROM websoft_ids WHERE websoft_id = :websoft_id;
CREATE TABLE websoft_ids (
    websoft_id  bigint PRIMARY KEY,
    catalog     text NOT NULL,
    id          uuid NOT NULL DEFAULT gen_random_uuid(),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE ( catalog, id )
);


-- Аналог каталога collaborators WebSoft: сотрудник с основной
-- должностью, подразделением и организацией.
CREATE VIEW v_collaborators AS
SELECT
    c.id,
    c.code,
    c.fullname,
    c.login,
    c.email,
    c.hire_date,
    c.dismiss_date,
    c.is_dismiss,
    p.id    AS position_id,
    p.name  AS position_name,
    s.id    AS position_parent_id,
    s.name  AS position_parent_name,
    o.id    AS org_id,
    o.name  AS org_name
FROM collaborators c
LEFT JOIN positions p ON p.id = c.main_position_id
LEFT JOIN subdivisions s ON s.id = p.subdivision_id
LEFT JOIN orgs o ON o.id = s.org_id;


-- Локальные учётные записи отделены от кадровых карточек.
CREATE TABLE accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    login text NOT NULL CHECK (
        char_length(login) BETWEEN 3 AND 128
        AND login COLLATE "C" !~ '[^A-Za-z0-9._@+-]'
    ),
    password_hash text NOT NULL CHECK (length(password_hash) > 0),
    role text NOT NULL CHECK (role='admin'),
    is_active boolean NOT NULL DEFAULT true,
    collaborator_id uuid UNIQUE REFERENCES collaborators(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    blocked_by_dismissal boolean NOT NULL DEFAULT false,
    CONSTRAINT accounts_dismissal_check CHECK (NOT blocked_by_dismissal OR (NOT is_active AND collaborator_id IS NOT NULL))
);

CREATE UNIQUE INDEX accounts_login_lower_idx ON accounts (lower(login));

CREATE TRIGGER set_updated_at BEFORE UPDATE ON accounts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Исходный токен хранится только у клиента; здесь SHA-256 (32 байта).
CREATE TABLE auth_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);

CREATE INDEX auth_sessions_account_id_idx ON auth_sessions (account_id);
CREATE INDEX auth_sessions_expires_at_idx ON auth_sessions (expires_at);


CREATE TABLE portal_credentials (
    collaborator_id uuid PRIMARY KEY REFERENCES collaborators(id) ON DELETE CASCADE,
    password_hash text NOT NULL CHECK (length(password_hash) > 0),
    is_active boolean NOT NULL DEFAULT true
);

CREATE TABLE portal_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    collaborator_id uuid NOT NULL REFERENCES portal_credentials(collaborator_id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at)
);
CREATE INDEX portal_sessions_collaborator_idx ON portal_sessions (collaborator_id);
CREATE INDEX portal_sessions_expires_at_idx ON portal_sessions (expires_at);

-- Примеры запросов (psql, параметры через :имя).
--
-- Сотрудники подразделения вместе с дочерними:
--
--   WITH RECURSIVE tree AS (
--       SELECT id FROM subdivisions WHERE id = :sub_id
--       UNION ALL
--       SELECT s.id FROM subdivisions s JOIN tree t ON s.parent_id = t.id
--   )
--   SELECT c.*
--   FROM tree
--   JOIN positions p ON p.subdivision_id = tree.id
--   JOIN collaborators c ON c.id = p.collaborator_id;
--
-- Непосредственный руководитель сотрудника: сначала назначенный ему
-- лично (depth 0), иначе ближайший при подъёме по подразделениям.
-- Тип — main или не указан (как трактовать пустой тип — уточнить).
--
--   WITH RECURSIVE up AS (
--       SELECT s.id, s.parent_id, 1 AS depth
--       FROM collaborators c
--       JOIN positions p ON p.id = c.main_position_id
--       JOIN subdivisions s ON s.id = p.subdivision_id
--       WHERE c.id = :person_id
--       UNION ALL
--       SELECT s.id, s.parent_id, up.depth + 1
--       FROM subdivisions s JOIN up ON s.id = up.parent_id
--   ),
--   candidates AS (
--       SELECT fm.person_id, fm.boss_type_id, 0 AS depth
--       FROM func_managers fm
--       WHERE fm.collaborator_id = :person_id
--       UNION ALL
--       SELECT fm.person_id, fm.boss_type_id, up.depth
--       FROM up JOIN func_managers fm ON fm.subdivision_id = up.id
--   )
--   SELECT cd.person_id
--   FROM candidates cd
--   LEFT JOIN boss_types bt ON bt.id = cd.boss_type_id
--   WHERE cd.person_id <> :person_id
--       AND ( bt.code = 'main' OR cd.boss_type_id IS NULL )
--   ORDER BY cd.depth
--   FETCH FIRST 1 ROWS WITH TIES;
--
-- Поиск по настраиваемому полю (без индекса — полный просмотр):
--
--   SELECT id, fullname FROM collaborators
--   WHERE data -> 'custom' ->> 'NFS_EMP_NO' = :emp_no;

-- Банк вопросов, конструктор и последовательные публикации.
CREATE FUNCTION testing_document(doc jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT (jsonb_typeof(doc) = 'object'
        AND jsonb_typeof(doc->'schema_version') = 'number'
        AND doc->>'schema_version' ~ '^[1-9][0-9]*$') IS TRUE
$$;

CREATE TABLE questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text,
    title text NOT NULL CHECK (btrim(title) <> ''),
    type text NOT NULL DEFAULT 'multiple_choice' CHECK (type IN (
        'multiple_choice','multiple_response','gap_fill','numerical_fill_in_blank','match_item','order')),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','archive')),
    content text,
    default_points numeric(12,4) NOT NULL DEFAULT 1 CHECK (default_points > 0 AND default_points <> 'NaN'),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text,
    updated_by text,
    CHECK (NOT data ? 'answers' OR jsonb_typeof(data->'answers') = 'array'),
    CHECK (status <> 'active' OR NULLIF(btrim(content),'') IS NOT NULL)
);
COMMENT ON COLUMN questions.data IS 'Варианты со стабильными UUID, эталоны, правила проверки и обратная связь.';

CREATE TABLE tests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text,
    name text NOT NULL CHECK (btrim(name) <> ''),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','closed','archive')),
    access_mode text NOT NULL DEFAULT 'assigned' CHECK (access_mode IN ('assigned','open')),
    passing_percent numeric(5,2) CHECK (passing_percent BETWEEN 0 AND 100),
    passing_points numeric(18,4) CHECK (passing_points BETWEEN 0 AND 99999999999999.9999),
    CONSTRAINT tests_passing_threshold_check CHECK (passing_percent IS NULL OR passing_points IS NULL),
    time_limit_seconds integer CHECK (time_limit_seconds > 0),
    completion_period_days integer CHECK (completion_period_days > 0),
    result_validity_days integer CHECK (result_validity_days > 0),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    created_by text,
    updated_by text
);
COMMENT ON COLUMN tests.data IS 'Инструкции, навигация, таймеры, показ результатов и шкала оценок.';

CREATE TABLE test_sections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    code text,
    name text NOT NULL CHECK (btrim(name) <> ''),
    sort_order integer NOT NULL CHECK (sort_order > 0),
    selection_mode text NOT NULL DEFAULT 'all',
    selection_count integer,
    order_mode text NOT NULL DEFAULT 'sequential' CHECK (order_mode IN ('sequential','random')),
    passing_percent numeric(5,2) CHECK (passing_percent BETWEEN 0 AND 100),
    passing_points numeric(18,4) CHECK (passing_points BETWEEN 0 AND 99999999999999.9999),
    CONSTRAINT test_sections_passing_threshold_check CHECK (passing_percent IS NULL OR passing_points IS NULL),
    time_limit_seconds integer CHECK (time_limit_seconds > 0),
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    UNIQUE (test_id, id),
    UNIQUE (test_id, sort_order) DEFERRABLE,
    CHECK ((selection_mode = 'all' AND selection_count IS NULL)
        OR (selection_mode = 'random' AND selection_count IS NOT NULL AND selection_count > 0))
);

CREATE TABLE test_questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    section_id uuid NOT NULL,
    question_id uuid NOT NULL REFERENCES questions(id),
    sort_order integer NOT NULL CHECK (sort_order > 0),
    points numeric(12,4) CHECK (points > 0 AND points <> 'NaN'),
    max_answer_attempts integer CHECK (max_answer_attempts > 0),
    is_required boolean NOT NULL DEFAULT false,
    data jsonb NOT NULL DEFAULT '{"schema_version":1}' CHECK (testing_document(data)),
    FOREIGN KEY (test_id, section_id) REFERENCES test_sections(test_id, id),
    UNIQUE (test_id, question_id),
    UNIQUE (section_id, sort_order) DEFERRABLE
);
COMMENT ON COLUMN test_questions.points IS 'NULL означает использование default_points при публикации.';
COMMENT ON COLUMN test_questions.max_answer_attempts IS 'NULL означает наследование числа попыток ответа из банка вопросов.';
CREATE INDEX ix_test_questions_question ON test_questions(question_id, test_id);

CREATE TABLE test_versions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    test_id uuid NOT NULL REFERENCES tests(id),
    version integer NOT NULL CHECK (version > 0),
    source_revision bigint NOT NULL CHECK (source_revision > 0),
    restored_from_version_id uuid,
    published_at timestamptz NOT NULL DEFAULT now(),
    published_by uuid NOT NULL REFERENCES accounts(id),
    published_by_login text NOT NULL CHECK (btrim(published_by_login) <> ''),
    data jsonb NOT NULL CHECK (testing_document(data)),
    UNIQUE (test_id, version),
    UNIQUE (test_id, id),
    FOREIGN KEY (test_id, restored_from_version_id) REFERENCES test_versions(test_id, id),
    CHECK (restored_from_version_id <> id)
);
COMMENT ON TABLE test_versions IS 'Неизменяемые снимки с эталонами ответов. Доступны только администраторам.';

CREATE FUNCTION testing_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'История % защищена от операции %', TG_TABLE_NAME, TG_OP USING ERRCODE = '23514';
END;
$$;
CREATE TRIGGER protect_version BEFORE UPDATE OR DELETE ON test_versions
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();

CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_versions
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

-- Восстановление копирует документ и исходную редакцию более ранней версии.
CREATE FUNCTION check_test_restore() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM test_versions v WHERE v.test_id = NEW.test_id
            AND v.id = NEW.restored_from_version_id AND v.version < NEW.version
            AND v.source_revision = NEW.source_revision AND v.data = NEW.data
    ) THEN
        RAISE EXCEPTION 'Публикация не совпадает с восстанавливаемой версией' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER check_restore AFTER INSERT ON test_versions
    FOR EACH ROW WHEN (NEW.restored_from_version_id IS NOT NULL)
    EXECUTE FUNCTION check_test_restore();

-- Редакция служит для сравнения, пропуски номеров при пакетной записи допустимы.
CREATE FUNCTION testing_revision() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.revision IS DISTINCT FROM OLD.revision AND NEW.revision IS DISTINCT FROM OLD.revision + 1 THEN
        RAISE EXCEPTION 'Недопустимая редакция' USING ERRCODE = '23514';
    END IF;
    NEW.revision := OLD.revision + 1;
    RETURN NEW;
END;
$$;

CREATE TRIGGER bump_revision BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON questions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER bump_revision BEFORE UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION testing_revision();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_updated_at BEFORE UPDATE ON tests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE FUNCTION testing_touch_parent() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NEW.test_id <> OLD.test_id THEN
        RAISE EXCEPTION 'Нельзя менять тест у элемента конструктора' USING ERRCODE = '23514';
    END IF;
    UPDATE tests SET revision = revision + 1 WHERE id = coalesce(NEW.test_id, OLD.test_id);
    RETURN NULL;
END;
$$;
CREATE TRIGGER touch_parent AFTER INSERT OR UPDATE OR DELETE ON test_sections
    FOR EACH ROW EXECUTE FUNCTION testing_touch_parent();
CREATE TRIGGER touch_parent AFTER INSERT OR UPDATE OR DELETE ON test_questions
    FOR EACH ROW EXECUTE FUNCTION testing_touch_parent();

CREATE VIEW v_questions AS
SELECT q.id, q.code, q.title, q.type, q.status, q.default_points,
    coalesce(jsonb_array_length(q.data->'answers'), 0) AS answers_count,
    (SELECT count(*) FROM test_questions i WHERE i.question_id = q.id) AS tests_count,
    q.revision, q.created_at, q.updated_at, q.created_by, q.updated_by
FROM questions q;

-- Незаданный числовой порог допускается в конструкторе, но блокирует публикацию.
CREATE FUNCTION testing_threshold_ready(mode text, percent_value numeric, points numeric, minimum numeric)
RETURNS boolean LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT CASE mode
        WHEN 'none' THEN percent_value IS NULL AND points IS NULL
        WHEN 'percent' THEN percent_value IS NOT NULL AND points IS NULL
        WHEN 'points' THEN percent_value IS NULL AND points <= minimum
        ELSE false
    END IS TRUE
$$;

-- Состав сравниваем по размещениям, редакции вопросов отдельно от редакции теста.
CREATE OR REPLACE VIEW v_tests AS
SELECT t.id, t.code, t.name, t.status, t.access_mode,
    s.sections_count, s.questions_count, s.selected_questions_count,
    t.passing_percent, t.time_limit_seconds,
    v.version AS published_version, v.published_at,
    (v.source_revision IS DISTINCT FROM t.revision OR d.structure_changed) AS has_unpublished_changes,
    d.changed_questions_count > 0 AS has_changed_questions,
    s.has_archived_questions, d.changed_questions_count,
    (s.sections_count > 0 AND s.valid
        AND testing_threshold_ready(m.passing_mode, t.passing_percent, t.passing_points, s.minimum_points)) AS can_publish,
    t.revision, m.passing_mode, t.passing_points
FROM tests t
CROSS JOIN LATERAL (
    -- У старого теста отсутствие процента всегда означает незавершённый порог.
    -- Сравниваем версии как текст без приведений произвольного JSONB к integer.
    SELECT CASE t.data->>'schema_version'
        WHEN '1' THEN 'percent'
        WHEN '2' THEN t.data->>'passing_mode'
    END AS passing_mode
) m
LEFT JOIN LATERAL (
    SELECT version, published_at, source_revision, data FROM test_versions
    WHERE test_id = t.id ORDER BY version DESC LIMIT 1
) v ON true
CROSS JOIN LATERAL (
    SELECT count(*) AS sections_count,
        coalesce(sum(n.total), 0)::bigint AS questions_count,
        coalesce(sum(coalesce(b.selection_count, n.total)), 0)::bigint AS selected_questions_count,
        coalesce(bool_or(n.archived), false) AS has_archived_questions,
        sum(n.minimum_points) AS minimum_points,
        bool_and(n.total > 0 AND n.valid
            AND (b.selection_count IS NULL OR b.selection_count BETWEEN n.required_count AND n.total)
            AND CASE b.data->>'schema_version'
                WHEN '1' THEN b.passing_points IS NULL
                WHEN '2' THEN t.data->>'schema_version' = '2' AND testing_threshold_ready(
                    b.data->>'passing_mode', b.passing_percent, b.passing_points, n.minimum_points)
                ELSE false
            END) AS valid
    FROM test_sections b
    CROSS JOIN LATERAL (
        SELECT count(*) AS total, count(*) FILTER (WHERE is_required) AS required_count,
            bool_or(status = 'archive') AS archived, bool_and(valid) AS valid,
            sum(effective_points) FILTER (WHERE b.selection_count IS NULL OR pos <= b.selection_count) AS minimum_points
        FROM (
            -- Сначала все обязательные вопросы, затем самые дешёвые до размера выборки.
            SELECT i.is_required, q.status, coalesce(i.points, q.default_points) AS effective_points,
                row_number() OVER (ORDER BY i.is_required DESC, coalesce(i.points, q.default_points)) AS pos,
                q.status = 'active' AND q.data->>'schema_version' IN ('1','2')
                    AND i.data->>'schema_version' = '1'
                    AND (i.max_answer_attempts IS NULL OR t.data->>'schema_version' = '2') AS valid
            FROM test_questions i JOIN questions q ON q.id = i.question_id
            WHERE i.section_id = b.id
        ) items
    ) n
    WHERE b.test_id = t.id
) s
CROSS JOIN LATERAL (
    SELECT coalesce(bool_or(c.id IS DISTINCT FROM p.item->>'id'
        OR c.section_id IS DISTINCT FROM p.section_id
        OR c.question_id IS DISTINCT FROM p.item->>'question_id'), false) AS structure_changed,
        count(*) FILTER (WHERE c.revision IS DISTINCT FROM p.item->>'question_revision'
            AND c.id IS NOT NULL AND p.item IS NOT NULL) AS changed_questions_count
    FROM (
        SELECT i.id::text, i.section_id::text, i.question_id::text, q.revision::text
        FROM test_questions i JOIN questions q ON q.id = i.question_id WHERE i.test_id = t.id
    ) c
    FULL JOIN (
        SELECT b->>'id' AS section_id, item
        FROM jsonb_path_query(v.data, 'strict $.sections[*]', '{}', true) b
        CROSS JOIN jsonb_path_query(b, 'strict $.items[*]', '{}', true) item
    ) p ON c.question_id = p.item->>'question_id'
) d;

-- Назначение закрепляет публикацию и кадровый снимок первого запуска.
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
    attempts_started integer NOT NULL DEFAULT 0 CHECK (attempts_started >= 0),
    credited_attempt_id uuid,
    next_attempt_at timestamptz,
    effective_due_at timestamptz,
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
    CONSTRAINT assignment_invalidation CHECK ((invalidated_at IS NULL AND invalidated_by IS NULL AND invalidation_reason IS NULL)
        OR (invalidated_at IS NOT NULL AND status = 'completed' AND invalidated_by IS NOT NULL
            AND NULLIF(btrim(invalidation_reason),'') IS NOT NULL))
);
COMMENT ON COLUMN test_assignments.assignment_key IS 'Стабильный ключ операции, независимый от номера публикации.';
COMMENT ON COLUMN test_assignments.source_item_id IS 'Экземпляр этапа процесса сотрудника, без ссылки на шаблон.';
COMMENT ON COLUMN test_assignments.data IS 'Сведения назначения, включая исходный документ до миграции 013.';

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
    attempt_id uuid NOT NULL,
    section_position integer NOT NULL CHECK (section_position > 0),
    max_answer_attempts integer CHECK (max_answer_attempts > 0),
    attempts_used integer NOT NULL DEFAULT 0,
    answer_locked boolean NOT NULL DEFAULT false,
    question_deadline timestamptz,
    time_expired boolean NOT NULL DEFAULT false,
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
    CHECK (answer IS NULL OR started_at IS NOT NULL),
    CHECK (answer IS NOT NULL OR (is_correct IS NULL AND coalesce(score,0) = 0)),
    CHECK (started_at <= answered_at)
);
COMMENT ON COLUMN test_assignment_answers.data IS 'Порядок вариантов и настройки, зафиксированные при запуске.';
CREATE INDEX ix_test_answers_question ON test_assignment_answers(question_id, question_revision);
CREATE INDEX ix_test_answers_section ON test_assignment_answers(assignment_id, section_id);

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
    effective_due_at timestamptz,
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
COMMENT ON COLUMN test_assignment_attempts.effective_due_at IS 'Фактический срок назначения при запуске с учётом продлений до закрытия этой попытки.';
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

-- Журнал подтверждённых операций. При массовой выдаче назначения связаны
-- с общей записью по creation_operation_id, общей редакции у них нет.
CREATE TABLE test_assignment_operations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    action text NOT NULL CHECK (action IN ('create','bulk_create','reassign','self_assign','update','extend','cancel','invalidate')),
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
    CONSTRAINT assignment_operation_reason CHECK (action NOT IN ('cancel','invalidate')
        OR (jsonb_typeof(data->'reason') = 'string' AND data->>'reason' ~ '[^[:space:]]') IS TRUE)
);
COMMENT ON COLUMN test_assignment_operations.data IS 'Подтверждение операции и параметры до и после изменения. Для отмены и аннулирования обязателен reason.';
CREATE UNIQUE INDEX ix_test_operations_invalidate ON test_assignment_operations(assignment_id)
    WHERE action = 'invalidate';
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

ALTER TABLE test_assignment_answers
    ADD FOREIGN KEY (assignment_id, attempt_id) REFERENCES test_assignment_attempts(assignment_id, id),
    ADD UNIQUE (attempt_id, item_id),
    ADD UNIQUE (attempt_id, position),
    ADD UNIQUE (attempt_id, section_id, section_position),
    ADD CONSTRAINT answer_attempts_limit CHECK (attempts_used >= 0 AND attempts_used <= max_answer_attempts),
    ADD CONSTRAINT answer_timer CHECK (question_deadline IS NULL OR (started_at IS NOT NULL AND question_deadline > started_at)),
    ADD CONSTRAINT answer_expired CHECK (NOT time_expired OR (answer_locked AND question_deadline IS NOT NULL));
CREATE INDEX ix_test_answers_deadline ON test_assignment_answers(attempt_id, question_deadline)
    WHERE question_deadline IS NOT NULL AND NOT time_expired;

CREATE TRIGGER prevent_delete BEFORE DELETE ON test_assignments
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignments
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_delete BEFORE DELETE ON test_assignment_answers
    FOR EACH ROW EXECUTE FUNCTION testing_reject_change();
CREATE TRIGGER prevent_truncate BEFORE TRUNCATE ON test_assignment_answers
    FOR EACH STATEMENT EXECUTE FUNCTION testing_reject_change();

CREATE FUNCTION guard_test_assignment() RETURNS trigger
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
CREATE CONSTRAINT TRIGGER check_assignment AFTER INSERT OR UPDATE ON test_assignments
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_assignment_attempts();
CREATE CONSTRAINT TRIGGER check_attempt AFTER INSERT OR UPDATE OF status, current_section_id, current_position,
    effective_due_at, expires_at ON test_assignment_attempts
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_assignment_attempts();

CREATE FUNCTION guard_test_answer() RETURNS trigger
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
CREATE VIEW v_test_results AS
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
    FROM test_assignment_answers a JOIN test_assignments t ON t.credited_attempt_id = a.attempt_id
    WHERE t.status = 'completed' AND t.invalidated_at IS NULL
    GROUP BY a.question_id, a.question_revision
) counts;
