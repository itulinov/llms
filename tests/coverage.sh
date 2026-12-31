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
expect_failure check_go_coverage "${go_profile/100 1/0 0}" "пустой общий файл"
expect_failure check_go_coverage "${go_profile/8 3/8 broken}" "нечисловой счётчик выполнений"
expect_failure check_go_coverage "${go_profile/100 1/100}" "пропущен счётчик общего файла"
expect_failure check_go_coverage "${go_profile/2 0/2 -1}" "отрицательное число выполнений"
expect_failure check_go_coverage "${go_profile/8 3/8.5 3}" "дробное число операторов"
expect_failure check_go_coverage "${go_profile/8 3/8 3 1}" "лишний столбец"
expect_failure check_go_coverage "$go_profile"$'\ncorporate-lms/api/search.go:2.1,3.1 1 bad' "повреждён следующий блок"
expect_failure check_js_coverage "${js_profile/LF:100/LF:0}" "пустой общий файл"
expect_failure check_js_coverage "${js_profile/LH:0/}" "нет числа выполненных строк"
expect_failure check_js_coverage "${js_profile/LH:8/LH:9}" "выполнено больше строк, чем есть"
expect_failure check_js_coverage "${js_profile/end_of_record/}" "незаконченная запись LCOV"

# 79,999% округляется до 80,00% только при выводе.
below_go=${go_profile/8 3/79999 3}
below_js=${js_profile/LF:8/LF:99998}
expect_failure check_go_coverage "${below_go/2 0/20001 0}" "79,999%"
expect_failure check_js_coverage "${below_js/LH:8/LH:79999}" "79,999%"

# Сверяем списки самих скриптов с исходниками. Каждая единица логики
# конструктора, публикаций, прохождений и назначений входит в расчёт ровно один раз.
report_files() (
    source "scripts/check-test-$1-coverage.sh"
    printf 'api/%s.go\n' "${server[@]}"
    if (( ${#client[@]} )); then
        printf '%s\n' "${client[@]}"
    fi
)

source_files() {
    find api -maxdepth 1 -name 'test*.go' ! -name '*_test.go'
    find admin/src/Tests admin/src/TestAssignments -name '*.js' ! -name index.js
    find portal -name 'self-assignment*.js'
}

builder=$(report_files builder)
publication=$(report_files publication)
attempt=$(report_files attempt)
assignment=$(report_files assignment)
diff -u <(source_files | sort) <(printf '%s\n' "$builder" "$publication" "$attempt" "$assignment" | sort)
grep -Fx 'api/test_threshold.go' <<<"$builder"
grep -Fx 'api/test_attempt.go' <<<"$publication"
grep -Fx 'api/test_attempt_time.go' <<<"$publication"
grep -Fx 'api/test_attempt_result.go' <<<"$publication"
grep -Fx 'api/test_preview_assignment.go' <<<"$publication"
grep -Fx 'admin/src/Tests/TestCard/Preview/Introduction/helpers.js' <<<"$publication"
# Состав постоянного хранения проверяем независимо от массива в скрипте.
# Перенос файла в другой модуль не должен оставаться незамеченным.
attempt_files=(data variant store command start state answer finish assignment timeout upgrade)
diff -u <(printf 'api/test_attempt_%s.go\n' "${attempt_files[@]}" | sort) <(sort <<<"$attempt")
assignment_files() {
    find api -maxdepth 1 -name 'test_assignment*.go' ! -name '*_test.go'
    find admin/src/TestAssignments -name '*.js' ! -name index.js
    find portal -name 'self-assignment*.js'
}
diff -u <(assignment_files | sort) <(sort <<<"$assignment")
grep -Fx 'portal/self-assignment.js' <<<"$assignment"

# Общие файлы обязательны, но не могут поднять покрытие отдельного модуля.
check_server_profile() (
    source "scripts/check-test-$1-coverage.sh"
    if [[ $1 == attempt ]]; then
        (( ${#client[@]} == 0 && ${#shared_client[@]} == 0 ))
    fi
    profile=$(
        echo 'mode: atomic'
        printf 'corporate-lms/api/%s.go:1.1,2.1 8 1\n' "${server[@]}"
        printf 'corporate-lms/api/%s.go:2.1,3.1 2 0\n' "${server[@]}"
        printf 'corporate-lms/api/%s.go:1.1,2.1 100 1\n' "${shared_server[@]}"
    )
    check_go_coverage "$2" - <<<"$profile" | grep -F '80.00%'
    for file in "${server[@]}"; do
        block="corporate-lms/api/$file.go:1.1,2.1 8 1"
        expect_failure check_go_coverage "${profile/"$block"/"${block%1}0"}" "ниже 80% после пропуска блока $file"
    done
    for file in "${server[@]}" "${shared_server[@]}"; do
        expect_failure check_go_coverage "${profile//\/$file.go/\/missing.go}" "нет $file"
    done
    shared_server+=("${server[0]}")
    expect_failure check_go_coverage "$profile" "файл одновременно в основном и общем составе"
)
check_server_profile attempt "Попытки"
check_server_profile assignment "Назначения тестов"

source scripts/check-test-assignment-coverage.sh
profile=$(
    printf 'SF:%s\nLF:10\nLH:8\nend_of_record\n' "${client[@]}"
    printf 'SF:%s\nLF:100\nLH:100\nend_of_record\n' "${shared_client[@]}"
)
check_js_coverage "Назначения тестов" - <<<"$profile" | grep -F '80.00%'
expect_failure check_js_coverage "${profile/LH:8/LH:7}" "ниже 80% в назначениях"
for file in "${client[@]}" "${shared_client[@]}"; do
    expect_failure check_js_coverage "${profile/"$file"/missing.js}" "нет $file"
done
