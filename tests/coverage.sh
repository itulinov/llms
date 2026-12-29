#!/usr/bin/env bash
# Проверяем расчёт на небольших профилях без сборки и подключения к БД.
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/testing-coverage.sh

server=(questions question_conditions)
shared_server=(search)
client=(answers.js conditions.js)
shared_client=(structure-api.js)

go_profile='mode: atomic
corporate-lms/api/questions.go:1.1,2.1 8 3
corporate-lms/api/question_conditions.go:1.1,2.1 2 0
corporate-lms/api/search.go:1.1,2.1 100 1'
js_profile='SF:answers.js
LF:8
LH:8
end_of_record
SF:conditions.js
LF:2
LH:0
end_of_record
SF:structure-api.js
LF:100
LH:100
end_of_record'

expect_failure() {
    if "$1" "Проверка" - <<<"$2" >/dev/null 2>&1; then
        echo "$1 принял некорректный профиль ($3)" >&2
        exit 1
    fi
}

# Ровно 80% достаточно. Повторные вызовы и покрытие общего кода не дают
# дополнительных баллов, непокрытые файлы входят в знаменатель.
check_go_coverage "Проверка" - <<<"$go_profile" | grep -F '8 из 10'
check_js_coverage "Проверка" - <<<"$js_profile" | grep -F '8 из 10'
expect_failure check_go_coverage "${go_profile/8 3/7 3}" "меньше 80%"
expect_failure check_js_coverage "${js_profile/LH:8/LH:7}" "меньше 80%"
expect_failure check_go_coverage "${go_profile/question_conditions/other}" "нет файла"
expect_failure check_js_coverage "${js_profile/conditions/other}" "нет файла"
expect_failure check_go_coverage "${go_profile/search/other}" "нет общего файла"
expect_failure check_js_coverage "${js_profile/structure-api/other}" "нет общего файла"
expect_failure check_go_coverage "${go_profile/2 0/0 0}" "пустой файл"
expect_failure check_js_coverage "${js_profile/LF:2/LF:0}" "пустой файл"
