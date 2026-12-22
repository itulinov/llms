#!/usr/bin/env bash
# Только временная база. Обслуживающее подключение работает через postgres.
set -euo pipefail
cd "$(dirname "$0")/.."
check_db="lms_testing_check_${RANDOM}_$$"
psql_db() { docker compose exec -T db psql -X -q -v ON_ERROR_STOP=1 -U lms "$@"; }
cleanup() { psql_db -d postgres -c "DROP DATABASE IF EXISTS $check_db"; }
psql_db -d postgres -c "CREATE DATABASE $check_db"
trap cleanup EXIT
for file in postgres/migrations/*.sql postgres/tests/testing_schema.sql; do
    psql_db -d "$check_db" --single-transaction -f - < "$file"
done
echo 'Схема тестирования проверена'
