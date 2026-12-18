#!/usr/bin/env bash
# Изолированная проверка миграций 004 и 008; рабочую lms не изменяет.
set -euo pipefail
cd "$(dirname "$0")/.."
check_db="lms_auth_check_${RANDOM}_$$"
psql_db() { docker compose exec -T db psql -X -q -v ON_ERROR_STOP=1 -U lms "$@"; }
cleanup() { psql_db -d postgres -c "DROP DATABASE IF EXISTS $check_db"; }
psql_db -d postgres -c "CREATE DATABASE $check_db"
trap cleanup EXIT
for file in postgres/migrations/00[123]_*.sql; do
    psql_db -d "$check_db" --single-transaction -f - < "$file"
done
psql_db -d "$check_db" -c "INSERT INTO collaborators(lastname) VALUES ('Проверка')"
psql_db -d "$check_db" --single-transaction -f - < postgres/migrations/004_create_auth.sql
psql_db -d "$check_db" --single-transaction -f - < postgres/tests/auth_schema.sql
echo 'Проверки авторизации пройдены'

# В тестовой БД после 004 есть сотрудник с учётной записью staff.
for file in postgres/migrations/00[567]_*.sql; do
    psql_db -d "$check_db" --single-transaction -f - < "$file"
done
psql_db -d "$check_db" <<'SQL'
UPDATE accounts SET is_active=false WHERE login='staff';
INSERT INTO accounts(login,password_hash,role) VALUES ('admin','admin-hash','admin');
UPDATE collaborators SET login='different' WHERE lastname='Проверка';
SQL
if psql_db -d "$check_db" --single-transaction -f - < postgres/migrations/008_portal_access.sql; then
    echo 'Ожидался конфликт логинов при миграции 008' >&2
    exit 1
fi
psql_db -d "$check_db" <<'SQL'
UPDATE collaborators SET login=NULL WHERE lastname='Проверка';
INSERT INTO collaborators(lastname,is_dismiss) VALUES ('Уволен',true);
UPDATE accounts SET collaborator_id=(SELECT id FROM collaborators WHERE lastname='Уволен') WHERE login='admin';
SQL
if psql_db -d "$check_db" --single-transaction -f - < postgres/migrations/008_portal_access.sql; then
    echo 'Ожидалась защита последнего администратора при миграции 008' >&2
    exit 1
fi
psql_db -d "$check_db" -c "INSERT INTO accounts(login,password_hash,role) VALUES ('backup_admin','hash','admin')"
psql_db -d "$check_db" --single-transaction -f - < postgres/migrations/008_portal_access.sql
psql_db -d "$check_db" <<'SQL'
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM portal_credentials p JOIN collaborators c ON c.id=p.collaborator_id
        WHERE c.login='staff' AND p.password_hash='hash' AND NOT p.is_active)
        OR EXISTS (SELECT FROM accounts WHERE role<>'admin')
        OR NOT EXISTS (SELECT FROM accounts WHERE login='admin' AND password_hash='admin-hash' AND NOT is_active AND blocked_by_dismissal)
        OR NOT EXISTS (SELECT FROM accounts WHERE login='backup_admin' AND is_active)
    THEN RAISE EXCEPTION 'Ошибка переноса доступа 008'; END IF;
END $$;
SQL
echo 'Перенос учётных записей проверен'
