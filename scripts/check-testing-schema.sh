#!/usr/bin/env bash
# Только временная база. Обслуживающее подключение работает через postgres.
set -euo pipefail
cd "$(dirname "$0")/.."
check_db="lms_testing_check_${RANDOM}_$$"
psql_db() { docker compose exec -T db psql -X -q -v ON_ERROR_STOP=1 -U lms "$@"; }
cleanup() { psql_db -d postgres -c "DROP DATABASE IF EXISTS $check_db"; }
psql_db -d postgres -c "CREATE DATABASE $check_db"
trap cleanup EXIT
migration_012=postgres/migrations/012_extend_test_builder.sql
for file in postgres/migrations/*.sql; do
    if [[ $file == "$migration_012" ]]; then
        # Пробный переход 011 → 012 не оставляет данных в проверяемой БД.
        cat postgres/tests/testing_schema.sql "$file" | psql_db -d "$check_db" -v before_012=1 \
            -c BEGIN -f - -c 'SELECT pg_temp.check_upgrade_012()' -c ROLLBACK
        echo 'Сохранность данных при миграции 012 проверена'
    fi
    psql_db -d "$check_db" --single-transaction -f - < "$file"
    if [[ $file == "$migration_012" ]]; then
        # Оба варианта старого прохождения требуют именно схемы 012.
        for ambiguous in false true; do
            psql_db -d "$check_db" -v ambiguous="$ambiguous" -c BEGIN -f - -c ROLLBACK \
                < postgres/tests/testing_upgrade_013.sql
        done
        echo 'Восстанавливаемое и неоднозначное прохождения на схеме 012 проверены'
    fi
done
psql_db -d "$check_db" --single-transaction -f - < postgres/tests/testing_schema.sql
echo 'Схема тестирования проверена'
