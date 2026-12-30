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
    if [[ $file == postgres/migrations/012_extend_test_builder.sql ]]; then
        # Обновляем заполненную схему 011 и откатываем пробный прогон.
        # Затем проверяем все миграции и сценарии с чистого состояния.
        {
            echo 'BEGIN;'
            cat postgres/tests/testing_schema.sql "$file"
            echo 'SELECT pg_temp.check_upgrade_012();'
            echo 'ROLLBACK;'
        } | psql_db -d "$check_db" -v before_012=1 -f -
        echo 'Сохранность данных при миграции 012 проверена'
    fi
    psql_db -d "$check_db" --single-transaction -f - < "$file"
done
echo 'Схема тестирования проверена'
