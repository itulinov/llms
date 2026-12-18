-- Запускать в одной транзакции при остановленном API.
LOCK TABLE collaborators, accounts, auth_sessions IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (SELECT FROM accounts WHERE role='admin' AND is_active)
       AND NOT EXISTS (
           SELECT FROM accounts a LEFT JOIN collaborators c ON c.id=a.collaborator_id
           WHERE a.role='admin' AND a.is_active AND c.is_dismiss IS NOT TRUE
       ) THEN
        RAISE EXCEPTION 'Миграция заблокирует последнего активного администратора. Проверьте связи с уволенными сотрудниками.';
    END IF;
    IF EXISTS (
        SELECT FROM accounts a JOIN collaborators c ON c.id=a.collaborator_id
        WHERE a.role='employee' AND nullif(btrim(c.login),'') IS NOT NULL
          AND lower(c.login COLLATE pg_catalog.pg_c_utf8) <> lower(a.login COLLATE pg_catalog.pg_c_utf8)
    ) THEN
        RAISE EXCEPTION 'Кадровый логин отличается от логина employee. Согласуйте логины перед миграцией 008.';
    END IF;
    IF EXISTS (
        SELECT FROM accounts a JOIN collaborators c
          ON lower(c.login COLLATE pg_catalog.pg_c_utf8)=lower(a.login COLLATE pg_catalog.pg_c_utf8)
        WHERE a.role='employee' AND c.id<>a.collaborator_id
    ) THEN
        RAISE EXCEPTION 'Логин employee занят другим сотрудником. Устраните конфликт перед миграцией 008.';
    END IF;
END $$;

ALTER TABLE collaborators DISABLE TRIGGER set_card_authors;
ALTER TABLE collaborators DISABLE TRIGGER set_updated_at;
UPDATE collaborators c SET login=a.login FROM accounts a
WHERE a.role='employee' AND a.collaborator_id=c.id AND nullif(btrim(c.login),'') IS NULL;
ALTER TABLE collaborators ENABLE TRIGGER set_updated_at;
ALTER TABLE collaborators ENABLE TRIGGER set_card_authors;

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

-- У старых блокировок нет признака причины. Не разблокируем их автоматически.
INSERT INTO portal_credentials(collaborator_id,password_hash,is_active)
SELECT collaborator_id,password_hash,is_active FROM accounts WHERE role='employee';
DELETE FROM accounts WHERE role='employee';

ALTER TABLE accounts DROP CONSTRAINT accounts_check,
    DROP CONSTRAINT accounts_role_check,
    ADD CONSTRAINT accounts_role_check CHECK (role='admin'),
    ADD COLUMN blocked_by_dismissal boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT accounts_dismissal_check CHECK (NOT blocked_by_dismissal OR (NOT is_active AND collaborator_id IS NOT NULL));

-- Не оставлять активный доступ для ранее уволенного сотрудника.
UPDATE accounts a SET is_active=false, blocked_by_dismissal=true
FROM collaborators c WHERE c.id=a.collaborator_id AND c.is_dismiss AND a.is_active;
DELETE FROM auth_sessions s USING accounts a WHERE a.id=s.account_id AND NOT a.is_active;
