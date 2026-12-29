#!/usr/bin/env bash
# Из корня проекта с изолированной БД PostgreSQL 17 из инструкции README.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${AUTH_TEST_DATABASE_URL:?Нужен изолированный стенд PostgreSQL 17}"
reports=$(mktemp -d)
trap 'rm -rf "$reports"' EXIT

# Список явный, чтобы удаление файла или его отсутствие в профиле
# не уменьшало знаменатель. Общие файлы проверяем также на наличие.
server=(
    test_snapshot test_snapshot_read test_snapshot_validation
    test_publish test_versions test_restore test_variant test_grading
    test_result test_player_data test_preview test_preview_session
)
shared_server=(auth main tests test_read test_structure test_validation)
(
    cd api
    go test -race -count=1 -coverprofile="$reports/go.cover" ./...
)
awk -v files="${server[*]}" -v shared="${shared_server[*]}" '
    BEGIN {
        n = split(files " " shared, names)
        for (i = 1; i <= n; i++) required["corporate-lms/api/" names[i] ".go"] = 1
        n = split(files, names)
        for (i = 1; i <= n; i++) stage["corporate-lms/api/" names[i] ".go"] = 1
    }
    {
        split($1, path, ":")
        if ($2 > 0) delete required[path[1]]
        if (path[1] in stage) {
            total += $2
            if ($3 > 0) covered += $2
        }
    }
    END {
        for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
        if (length(required) || !total) exit 1
        printf "Публикации и предпросмотр Go: %d из %d операторов (%.2f%%)\n", covered, total, 100 * covered / total
        if (100 * covered < 80 * total) exit 1
    }
' "$reports/go.cover"

# Только прикладная логика, без JSX и файлов реэкспорта index.js.
client=(
    admin/src/Tests/{publication,usePublication,preview}.js
    admin/src/Tests/TestCard/Publications/{helpers,useVersions}.js
    admin/src/Tests/TestCard/Publications/VersionDetails/{helpers,useVersionDetails}.js
    admin/src/Tests/TestCard/Preview/{usePreview,Question/helpers,Result/helpers,Timing/useTimer}.js
)
shared_client=(
    admin/src/Tests/{TestCard/helpers,structure,testResponse,testSave,useTest}.js
    admin/src/{structure-api,useInfiniteList}.js
)
includes=()
for file in "${client[@]}" "${shared_client[@]}"; do
    includes+=("--test-coverage-include=$file")
done
node --test --experimental-test-coverage --test-coverage-lines=80 "${includes[@]}" \
    --test-reporter=spec --test-reporter-destination=stdout \
    --test-reporter=lcov --test-reporter-destination="$reports/js.info" \
    tests/test-builder.test.mjs tests/test-publication.test.mjs tests/test-preview.test.mjs

# Встроенный порог Node проверяет общий итог. Отдельно проверяем новые
# файлы без вклада ранее написанной логики конструктора.
awk -F: -v files="${client[*]}" -v shared="${shared_client[*]}" '
    BEGIN {
        n = split(files " " shared, names, " ")
        for (i = 1; i <= n; i++) required[names[i]] = 1
        n = split(files, names, " ")
        for (i = 1; i <= n; i++) stage[names[i]] = 1
    }
    $1 == "SF" { file = $2 }
    $1 == "LF" && $2 > 0 {
        delete required[file]
        if (file in stage) total += $2
    }
    $1 == "LH" && (file in stage) { covered += $2 }
    END {
        for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
        if (length(required) || !total) exit 1
        printf "Публикации и предпросмотр JavaScript: %d из %d строк (%.2f%%)\n", covered, total, 100 * covered / total
        if (100 * covered < 80 * total) exit 1
    }
' "$reports/js.info"
