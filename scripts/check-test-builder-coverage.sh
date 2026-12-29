#!/usr/bin/env bash
# Из корня проекта с AUTH_TEST_DATABASE_URL из инструкции README.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${AUTH_TEST_DATABASE_URL:?Нужен изолированный стенд PostgreSQL 17}"
profile=/tmp/llms-tests.cover
(
    cd api
    go test -race -count=1 -coverprofile="$profile" ./...
    go tool cover -func="$profile"
)

# В профиле Go второй столбец содержит число операторов блока,
# третий — число выполнений блока. Учитываем каждый оператор один раз.
awk '
    BEGIN {
        split("tests test_data test_read test_validation test_structure test_write", files)
        for (i in files) {
            required["corporate-lms/api/" files[i] ".go"] = 1
        }
    }
    {
        split($1, path, ":")
        if (path[1] in required) {
            seen[path[1]] = 1
            total += $2
            if ($3 > 0) covered += $2
        }
    }
    END {
        for (file in required) {
            if (!(file in seen)) {
                print "В профиле отсутствует " file > "/dev/stderr"
                exit 1
            }
        }
        if (!total) exit 1
        printf "Конструктор Go: %d из %d операторов (%.2f%%)\n", covered, total, 100 * covered / total
        if (100 * covered < 80 * total) exit 1
    }
' "$profile"

node --test --experimental-test-coverage --test-coverage-lines=80 \
    --test-coverage-include='admin/src/Tests/**/*.js' \
    --test-coverage-include='admin/src/App/useCardSession.js' \
    --test-coverage-include='admin/src/Questions/useQuestionUsage.js' \
    --test-coverage-include='admin/src/RecordCard/useCardError.js' \
    tests/test-builder.test.mjs tests/test-publication.test.mjs tests/test-preview.test.mjs
