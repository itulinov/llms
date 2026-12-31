#!/usr/bin/env bash
# Только временные базы. Обслуживающее подключение работает через postgres.
set -euo pipefail
cd "$(dirname "$0")/.."
check_db="lms_testing_check_${RANDOM}_$$"
upgrade_db="${check_db}_upgrade"
psql_db() { docker compose exec -T db psql -X -q -v ON_ERROR_STOP=1 -U lms "$@"; }
cleanup() {
    psql_db -d postgres -c "DROP DATABASE IF EXISTS $upgrade_db" -c "DROP DATABASE IF EXISTS $check_db"
}
psql_db -d postgres -c "CREATE DATABASE $check_db"
trap cleanup EXIT
migration_012=postgres/migrations/012_extend_test_builder.sql
migration_013=postgres/migrations/013_create_test_attempts.sql
migration_014=postgres/migrations/014_manage_test_assignments.sql
migration_015=postgres/migrations/015_test_result_invalidation.sql

dump_upgrade() {
    # Новые версии pg_dump добавляют случайный ключ для psql.
    docker compose exec -T db pg_dump -U lms "$upgrade_db" | sed '/^\\\(un\)\?restrict /d'
}

check_rollback() {
    local expected=$1 before after output
    shift
    before=$(dump_upgrade)
    if output=$(psql_db -d "$upgrade_db" --single-transaction -f - "$@" < "$migration_013" 2>&1); then
        echo 'Ожидался откат миграции 013' >&2
        exit 1
    fi
    if [[ "$output" != *"$expected"* ]]; then
        echo "Нет ожидаемой диагностики $expected: $output" >&2
        exit 1
    fi
    after=$(dump_upgrade)
    if [[ "$before" != "$after" ]]; then
        echo 'После отката миграции 013 изменилась схема или данные' >&2
        exit 1
    fi
}

check_upgrade_013() {
    local fixture=postgres/tests/testing_upgrade_013.sql active scenario
    cat "$fixture" "$migration_013" | psql_db -d "$check_db" -c BEGIN -f - \
        -c 'SELECT pg_temp.check_upgrade_013()' -c ROLLBACK

    # Фиксируем данные 012 в отдельной БД, чтобы проверить откат после
    # отказа миграции и сравнить все объекты и строки до и после ошибки.
    for scenario in ambiguous fixed_order extra_field numeric_scale; do
        psql_db -d postgres -c "CREATE DATABASE $upgrade_db TEMPLATE $check_db"
        psql_db -d "$upgrade_db" --single-transaction -c "SET LOCAL lms.fixture_013 = '$scenario'" -f - < "$fixture"
        active=$(psql_db -d "$upgrade_db" -At -c "SELECT id FROM test_assignments WHERE status='in_progress'")
        test -n "$active"
        check_rollback "013: невозможно однозначно восстановить назначения $active"
        psql_db -d postgres -c "DROP DATABASE $upgrade_db"
    done

    # Старую выдачу менять нельзя. Создаём заново однозначный вариант
    # и имитируем ошибку в самом конце транзакции после установки защиты.
    psql_db -d postgres -c "CREATE DATABASE $upgrade_db TEMPLATE $check_db"
    psql_db -d "$upgrade_db" --single-transaction -f - < "$fixture"
    check_rollback 'rollback_013' -c "DO \$\$ BEGIN RAISE EXCEPTION 'rollback_013'; END; \$\$"
    # Без подтверждения движка Go нельзя зафиксировать активную попытку.
    check_rollback 'active_013_assignment_id_fkey'
    active=$(psql_db -d "$upgrade_db" -At -c "SELECT id FROM test_assignments WHERE status='in_progress'")
    test -n "$active"
    psql_db -d "$upgrade_db" -c "UPDATE test_assignments SET last_activity_at=next_timeout_at WHERE status='in_progress'"
    check_rollback "013: невозможно однозначно восстановить назначения $active"
    psql_db -d "$upgrade_db" -c "UPDATE test_assignments SET last_activity_at=started_at+interval '20 seconds',
        data=data || '{\"sections\":[{}]}'::jsonb WHERE status='in_progress'"
    check_rollback "013: невозможно однозначно восстановить назначения $active"
    psql_db -d "$upgrade_db" -c "UPDATE test_assignments SET data=data-'sections', next_timeout_at=NULL WHERE status='in_progress'"
    check_rollback "013: невозможно однозначно восстановить назначения $active"
    psql_db -d "$upgrade_db" <<'SQL'
UPDATE test_assignments SET next_timeout_at=(data->>'section_deadline')::timestamptz,
    data=jsonb_set(data,'{current_section_id}','"invalid"') WHERE status='in_progress';
SQL
    check_rollback "013: невозможно однозначно восстановить назначения $active"
    echo 'Сохранность данных, диагностика и полный откат миграции 013 проверены'
}

check_upgrade_014_015() {
    # На копии 012 получаем реальные строки legacy. Без подтверждения
    # движком активную попытку не фиксируем. Отдельно проверяем COMMIT
    # и откат в TestPostgresSessions/TestAssignments/Upgrade014 и TestResults/Upgrade015.
    # Перед ALTER TABLE выполняем отложенные проверки добавленных назначений,
    # не затрагивая отложенный FK active_013, который проверяет команда Go.
    {
        cat postgres/tests/testing_upgrade_013.sql "$migration_013" postgres/tests/testing_upgrade_014.sql
        echo 'SET CONSTRAINTS check_assignment IMMEDIATE;'
        cat "$migration_014"
        echo 'SELECT pg_temp.check_migrated_014();'
        cat postgres/tests/testing_upgrade_015.sql
        cat "$migration_015"
        echo 'SELECT pg_temp.check_migrated_015();'
        echo 'SELECT pg_temp.invalidate_015();'
        echo 'SET CONSTRAINTS check_invalidation IMMEDIATE;'
    } | psql_db -d "$check_db" -c BEGIN -f - -c ROLLBACK
    echo 'Перенос сроков и сохранность данных при миграции 014 проверены'
    echo 'Сохранность данных и аннулирование результата после миграции 015 проверены'
}

for file in postgres/migrations/*.sql; do
    if [[ $file == "$migration_012" ]]; then
        # Пробный переход 011 → 012 не оставляет данных в проверяемой БД.
        cat postgres/tests/testing_schema.sql "$file" | psql_db -d "$check_db" -v before_012=1 \
            -c BEGIN -f - -c 'SELECT pg_temp.check_upgrade_012()' -c ROLLBACK
        echo 'Сохранность данных при миграции 012 проверена'
    elif [[ $file == "$migration_013" ]]; then
        check_upgrade_013
        check_upgrade_014_015
    fi
    psql_db -d "$check_db" --single-transaction -f - < "$file"
done
psql_db -d "$check_db" --single-transaction -f - < postgres/tests/testing_schema.sql
echo 'Схема тестирования проверена'
