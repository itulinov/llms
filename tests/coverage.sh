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
lcov_lines() {
    awk -v lines="$1" -v hits="$2" 'BEGIN {
        for (i = 1; i <= lines; i++) print "DA:" i "," (i <= hits ? 1 : 0)
        print "LF:" lines
        print "LH:" hits
        print "end_of_record"
    }'
}
lcov_record() {
    printf 'SF:%s\n' "$1"
    lcov_lines "$2" "$3"
}

js_profile=$(
    lcov_record answers.js 8 8
    lcov_record conditions.js 2 0
    lcov_record structure-api.js 100 100
)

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
expect_failure check_go_coverage "" "пустой профиль"
expect_failure check_js_coverage "" "пустой профиль"
expect_failure check_go_coverage "$go_profile"$'\n'"$go_profile" "два профиля Go"
expect_failure check_js_coverage "$js_profile"$'\n'"$js_profile" "два профиля LCOV"
expect_failure check_go_coverage "$go_profile"$'\ncorporate-lms/api/questions.go 10 0' "блок без координат"
expect_failure check_js_coverage "$js_profile"$'\nDA:1,0' "строка после конца записи"
expect_failure check_js_coverage "$js_profile"$'\nend_of_record' "повтор конца записи"
expect_failure check_js_coverage "$js_profile"$'\nSF:' "потеря имени файла"
expect_failure check_go_coverage "${go_profile/8 3/7 3}" "меньше 80%"
less_js=${js_profile/DA:8,1/DA:8,0}
expect_failure check_js_coverage "${less_js/LH:8/LH:7}" "меньше 80%"
expect_failure check_go_coverage "${go_profile/question_conditions/other}" "нет файла"
expect_failure check_js_coverage "${js_profile/conditions/other}" "нет файла"
expect_failure check_go_coverage "${go_profile/search/other}" "нет общего файла"
expect_failure check_js_coverage "${js_profile/structure-api/other}" "нет общего файла"
expect_failure check_go_coverage "${go_profile/2 0/0 0}" "пустой файл"
expect_failure check_js_coverage "${js_profile/LF:2/LF:0}" "пустой файл"
expect_failure check_go_coverage "${go_profile/100 1/0 0}" "пустой общий файл"
expect_failure check_go_coverage "${go_profile#*$'\n'}" "нет заголовка Go"
expect_failure check_go_coverage "${go_profile/atomic/broken}" "неизвестный режим Go"
expect_failure check_go_coverage "${go_profile/atomic/set}" "больше одного выполнения в режиме set"
expect_failure check_go_coverage "${go_profile/1.1,2.1/1.1,1.1}" "операторы в блоке нулевой длины"
expect_failure check_go_coverage "$go_profile"$'\nmode: atomic' "повтор заголовка Go"
expect_failure check_go_coverage "${go_profile/8 3/8 broken}" "нечисловой счётчик выполнений"
expect_failure check_go_coverage "${go_profile/100 1/100}" "пропущен счётчик общего файла"
expect_failure check_go_coverage "${go_profile/2 0/2 -1}" "отрицательное число выполнений"
expect_failure check_go_coverage "${go_profile/8 3/8.5 3}" "дробное число операторов"
expect_failure check_go_coverage "${go_profile/8 3/8 3 1}" "лишний столбец"
expect_failure check_go_coverage "$go_profile"$'\ncorporate-lms/api/search.go:2.1,3.1 1 bad' "повреждён следующий блок"
expect_failure check_go_coverage "${go_profile/1.1,2.1/broken}" "повреждён диапазон блока"
expect_failure check_go_coverage "${go_profile/1.1,2.1/0.1,2.1}" "нулевая строка Go"
expect_failure check_go_coverage "${go_profile/1.1,2.1/10.1,2.1}" "обратный диапазон строк Go"
expect_failure check_go_coverage "${go_profile/1.1,2.1/1.10,1.2}" "обратный диапазон столбцов Go"
expect_failure check_go_coverage "$go_profile"$'\ncorporate-lms/api/questions.go:1.1,2.1 8 1' "повтор блока"
expect_failure check_js_coverage "${js_profile/LF:100/LF:0}" "пустой общий файл"
expect_failure check_js_coverage "${js_profile/LH:0/}" "нет числа выполненных строк"
expect_failure check_js_coverage "${js_profile/LH:8/LH:9}" "выполнено больше строк, чем есть"
expect_failure check_js_coverage "${js_profile/end_of_record/}" "незаконченная запись LCOV"
expect_failure check_js_coverage "$js_profile"$'\n'"$(lcov_record answers.js 8 8)" "повтор файла"
expect_failure check_js_coverage "$js_profile"$'\nSF:structure-api.js' "оборванная повторная запись"
expect_failure check_js_coverage "${js_profile/LH:8/$'LH:0\nLH:8'}" "повтор LH"
expect_failure check_js_coverage "${js_profile/LF:100/$'LF:100\nLF:100'}" "повтор LF общего файла"
expect_failure check_js_coverage "${js_profile/LF:100/}" "нет LF общего файла"
expect_failure check_js_coverage "${js_profile/LF:8/$'DX:1,0\nLF:8'}" "повреждённый маркер DA"
expect_failure check_js_coverage "${js_profile/LF:100/$'LF:bad\nLF:100'}" "повреждённый LF общего файла"
expect_failure check_js_coverage "${js_profile/LH:8/LH:8:0}" "лишний столбец LH"
expect_failure check_js_coverage "${js_profile/end_of_record/end_of_record:broken}" "повреждён конец записи"

# Даже при корректных итоговых счётчиках частичный или повторный набор
# строк в отчёте Node не подтверждает заявленное покрытие.
expect_failure check_js_coverage "${js_profile/DA:2,0/}" "потеря строки DA"
expect_failure check_js_coverage "${js_profile/$'DA:1,0\nDA:2,0'/}" "потеря всех DA файла"
expect_failure check_js_coverage "$(grep -v '^DA:' <<<"$js_profile")" "только итоговые счётчики"
expect_failure check_js_coverage "${js_profile/DA:2,0/DA:1,0}" "повтор строки DA"
expect_failure check_js_coverage "${js_profile/DA:2,0/DA:2,1}" "LH расходится с DA"
expect_failure check_js_coverage "${js_profile/DA:2,0/DA:2,bad}" "повреждённый счётчик DA"
expect_failure check_js_coverage "${js_profile/DA:100,1/DA:99,1}" "повтор строки DA общего файла"

# Проверяем, что профиль принят и 79,999% округляется только при выводе.
expect_below_threshold() {
    local result
    if result=$("$1" "Проверка" -); then
        echo "$1 принял 79,999%" >&2
        exit 1
    fi
    [[ $result == *"79999 из 100000 "*" (80.00%)" ]]
}
below_go=${go_profile/8 3/79999 3}
expect_below_threshold check_go_coverage <<<"${below_go/2 0/20001 0}"
{
    lcov_record answers.js 99998 79999
    lcov_record conditions.js 2 0
    lcov_record structure-api.js 100 100
} | expect_below_threshold check_js_coverage

(
    source scripts/check-test-analytics-coverage.sh
    passed=$(printf '    --- PASS: %s (0.01s)\n' "${required_go_groups[@]}")
    check_go_groups - <<<"$passed"
    for invalid in "${passed/Export\/PDF/Export\/Other}" \
        "${passed/Analytics\/README/Analytics\/Other}" \
        "$passed"$'\n    --- SKIP: TestPostgresSessions/TestAnalytics/Details/Navigation (0.00s)'; do
        if check_go_groups - <<<"$invalid" >/dev/null 2>&1; then
            echo "Засчитан неполный прогон групп аналитики" >&2
            exit 1
        fi
    done
)

(
    reports=$(mktemp -d)
    trap 'rm -rf "$reports"' EXIT
    cd "$reports"
    for check in check_go_coverage check_js_coverage; do
        if "$check" "Проверка" missing.cover >/dev/null 2>&1; then
            echo "$check принял отсутствующий файл профиля" >&2
            exit 1
        fi
    done

    # Проверяем и сам запуск Node. Общий файл снижает суммарное покрытие
    # ниже 80%, хотя основной выполнен целиком.
    client=(main.mjs)
    shared_client=(shared.mjs)
    echo "import './main.mjs'" > sample.test.mjs
    echo "import './shared.mjs'" > main.mjs
    printf 'export function unused() {\n    return 1\n}\n' > shared.mjs
    check_client_coverage "Проверка Node" sample.test.mjs | grep -F 'Проверка Node JavaScript: 1 из 1'
    printf "import test from 'node:test'\ntest('run', () => {})\ntest.skip('missing', () => {})\n" >> sample.test.mjs
    if check_client_coverage "Проверка Node" sample.test.mjs >/dev/null 2>&1; then
        echo "Засчитан прогон с пропущенным тестом Node" >&2
        exit 1
    fi
)

# Сверяем списки самих скриптов с исходниками. Каждая единица логики
# каждого модуля входит в расчёт ровно один раз.
report_files() (
    source "scripts/check-$1-coverage.sh"
    printf 'api/%s.go\n' "${server[@]}"
    if (( ${#client[@]} )); then
        printf '%s\n' "${client[@]}"
    fi
)

analytics_client_files() {
    find admin/src/TestAnalytics -name '*.js' ! -name index.js
    # Имя index.js само по себе не исключает прикладную логику из порога.
    find admin/src/TestAnalytics -name index.js \
        -exec grep -qEv "^export \\{ default \\} from ['\"]\\./[^'\"]+\\.jsx['\"];?$" {} \; -print
}

source_files() {
    find api -maxdepth 1 -name 'test*.go' ! -name '*_test.go'
    find admin/src/Tests admin/src/TestAssignments admin/src/TestResults -name '*.js' ! -name index.js
    analytics_client_files
    find portal -name 'self-assignment*.js'
    find portal/test-player portal/test-results -name '*.js'
}

question_files() {
    find api -maxdepth 1 -name 'question*.go' ! -name '*_test.go'
    find admin/src/Questions -name '*.js' ! -name index.js
}
questions=$(report_files question)
builder=$(report_files test-builder)
publication=$(report_files test-publication)
attempt=$(report_files test-attempt)
assignment=$(report_files test-assignment)
player=$(report_files test-player)
result=$(report_files test-result)
analytics=$(report_files test-analytics)
diff -u <(question_files | sort) <(sort <<<"$questions")
diff -u <({ question_files; source_files; } | sort) \
    <(printf '%s\n' "$questions" "$builder" "$publication" "$attempt" "$assignment" "$player" "$result" "$analytics" | sort)

# После сверки остальных модулей в конструкторе должны остаться
# ровно те исходники, которые не вошли в их состав.
publication_files() {
    find api -maxdepth 1 ! -name '*_test.go' \( -name 'test_preview*.go' -o -name 'test_snapshot*.go' \)
    printf 'api/test_%s.go\n' publish versions restore variant grading result attempt attempt_time attempt_result player_data
    find admin/src/Tests/TestCard/{Preview,Publications} -name '*.js' ! -name index.js
    printf 'admin/src/Tests/%s.js\n' preview publication usePublication
}
diff -u <(publication_files | sort) <(sort <<<"$publication")
attempt_files=(data variant store command start state answer finish assignment timeout upgrade)
diff -u <(printf 'api/test_attempt_%s.go\n' "${attempt_files[@]}" | sort) <(sort <<<"$attempt")
assignment_files() {
    find api -maxdepth 1 -name 'test_assignment*.go' ! -name '*_test.go'
    find admin/src/TestAssignments -name '*.js' ! -name index.js
    find portal -name 'self-assignment*.js'
}
diff -u <(assignment_files | sort) <(sort <<<"$assignment")
grep -Fx 'portal/self-assignment.js' <<<"$assignment"
player_files() {
    find api -maxdepth 1 -name 'test_portal_player*.go' ! -name '*_test.go'
    find portal/test-player -name '*.js'
}
diff -u <(player_files | sort) <(sort <<<"$player")
result_files() {
    find api -maxdepth 1 ! -name '*_test.go' \( -name 'test_results*.go' -o -name 'test_portal_results*.go' \)
    find admin/src/TestResults -name '*.js' ! -name index.js
    find portal/test-results -name '*.js'
}
diff -u <(result_files | sort) <(sort <<<"$result")
analytics_files() {
    find api -maxdepth 1 -name 'test_analytics*.go' ! -name '*_test.go'
    analytics_client_files
}
diff -u <(analytics_files | sort) <(sort <<<"$analytics")

# Общие файлы обязательны в профиле, даже если скрипт меняет состав отчёта.
check_shared_files() (
    local module=$1 file shared
    shift
    source "scripts/check-$module-coverage.sh"
    shared=$(printf 'api/%s.go\n' "${shared_server[@]}"; printf '%s\n' "${shared_client[@]}")
    for file in "$@"; do
        if ! grep -Fxq "$file" <<<"$shared"; then
            echo "В составе общих файлов $module отсутствует $file" >&2
            exit 1
        fi
    done
)
check_shared_files test-player \
    api/{main,auth,portal,employees,test_assignment_read,test_assignment_self}.go \
    api/test_attempt_{command,state,store}.go portal/{app,self-assignment}.js
check_shared_files test-analytics \
    api/{main,auth,store,employees,questions,question_data,question_validation,question_conditions}.go \
    api/test_{data,validation,threshold,publish,versions,snapshot,snapshot_validation,grading,result,variant,player_data}.go \
    api/test_assignment_{data,validation,store,read}.go api/test_attempt_{data,store,variant,assignment,time}.go \
    api/test_results_{data,read,attempts,protocol,events}.go \
    admin/src/{App/useCardSession,structure-api,useInfiniteList,RecordCard/useCardError}.js \
    admin/src/AdminWorkspace/{helpers,useAdminWorkspace,RecordDialog/helpers,RecordDialog/useRecordDialog}.js \
    admin/src/Questions/{answers,conditions,helpers}.js \
    admin/src/TestAssignments/{AssignmentCard/helpers,dates,helpers,validation}.js \
    admin/src/TestResults/{helpers,protocolResponse,resultApi,resultResponse,useResultDetails,useTestResult}.js \
    admin/src/TestResults/ResultCard/{helpers,Protocol/helpers,Sections/helpers}.js \
    admin/src/Tests/{gradingScale,helpers,numbers,sections,structure,summary,testResponse}.js
check_shared_files test-result \
    api/{main,auth,portal,search,test_result,test_player_data,test_portal_player_data}.go \
    api/test_assignment_{data,history,operation,store}.go api/test_attempt_{data,state,store,variant}.go \
    admin/src/AdminWorkspace/{helpers,useAdminWorkspace,RecordDialog/helpers,RecordTable/RecordRow/helpers}.js \
    admin/src/AdminWorkspace/RelatedRecords/{useRelatedLinks,useRelatedTable}.js \
    admin/src/{App/useCardSession,useInfiniteList}.js \
    admin/src/TestAssignments/{AssignmentCard,AssignmentFilters}/helpers.js \
    admin/src/TestAssignments/RelatedAssignments/{useAssignmentLinks,useRelatedAssignments}.js \
    admin/src/Tests/{numbers,testResponse,useTest,TestCard/helpers,TestCard/Preview/Result/helpers}.js \
    portal/app.js portal/test-player/{api,response,assignments,completion,player}.js

# В каждом модуле даём основным файлам ровно 80%, общим — сначала 100%, затем 0%.
# Потеря одного оператора или строки любого основного файла должна снизить
# итог, даже если при выводе он всё ещё округляется до 80,00%.
check_server_profile() (
    local profile file block
    profile=$(
        echo 'mode: atomic'
        printf 'corporate-lms/api/%s.go:1.1,2.1 79999 1\n' "${server[@]}"
        printf 'corporate-lms/api/%s.go:2.1,3.1 1 1\n' "${server[@]}"
        printf 'corporate-lms/api/%s.go:3.1,4.1 20000 0\n' "${server[@]}"
        printf 'corporate-lms/api/%s.go:1.1,2.1 100 1\n' "${shared_server[@]}"
    )
    check_go_coverage "$1" - <<<"$profile" | grep -F '80.00%'
    check_go_coverage "$1" - <<<"${profile//100 1/100 0}" | grep -Fq '80.00%'
    for file in "${server[@]}"; do
        block="corporate-lms/api/$file.go:2.1,3.1 1 1"
        expect_failure check_go_coverage "${profile/"$block"/"${block%1}0"}" "ниже 80% после пропуска блока $file"
    done
    for file in "${server[@]}" "${shared_server[@]}"; do
        test -f "api/$file.go" || { echo "Нет исходного файла api/$file.go" >&2; exit 1; }
        expect_failure check_go_coverage "${profile//\/$file.go/\/missing.go}" "нет $file"
        expect_failure check_go_coverage "${profile//\/$file.go/\/${file}_test.go}" "вместо $file есть только тест"
        block="corporate-lms/api/$file.go:1.1,2.1"
        expect_failure check_go_coverage "$profile"$'\n'"$block 1 1" "повтор блока $file"
        expect_failure check_go_coverage "$profile"$'\n'"corporate-lms/api/$file.go:4.1,5.1 1 bad" "повреждённый счётчик $file"
    done
    shared_server+=("${server[0]}")
    expect_failure check_go_coverage "$profile" "файл одновременно в основном и общем составе"
)

check_client_profile() (
    local profile file record covered missed shared uncovered
    covered=$(lcov_lines 5 4)
    missed=$(lcov_lines 5 3)
    shared=$(lcov_lines 1 1)
    uncovered=$(lcov_lines 1 0)
    profile=$(
        for file in "${client[@]}"; do printf 'SF:%s\n%s\n' "$file" "$covered"; done
        for file in "${shared_client[@]}"; do printf 'SF:%s\n%s\n' "$file" "$shared"; done
    )
    check_js_coverage "$1" - <<<"$profile" | grep -F '80.00%'
    check_js_coverage "$1" - <<<"${profile//"$shared"/"$uncovered"}" | grep -Fq '80.00%'
    for file in "${client[@]}"; do
        record="SF:$file"$'\n'
        expect_failure check_js_coverage "${profile/"$record$covered"/"$record$missed"}" "ниже 80% после пропуска строки $file"
    done
    for file in "${client[@]}" "${shared_client[@]}"; do
        test -f "$file" || { echo "Нет исходного файла $file" >&2; exit 1; }
        expect_failure check_js_coverage "${profile/"$file"/missing.js}" "нет $file"
        expect_failure check_js_coverage "$profile"$'\nSF:'"$file"$'\n'"$shared" "повтор $file"
        record="SF:$file"$'\nDA:1,'
        expect_failure check_js_coverage "${profile/"$record"/"${record}bad"}" "повреждённый счётчик $file"
    done
    shared_client+=("${client[0]}")
    expect_failure check_js_coverage "$profile" "файл одновременно в основном и общем составе"
)

check_profiles() (
    source "scripts/check-$1-coverage.sh"
    check_server_profile "$2"
    if [[ $1 == test-attempt ]]; then
        (( ${#client[@]} == 0 && ${#shared_client[@]} == 0 ))
    else
        check_client_profile "$2"
    fi
)
check_profiles question "Банк вопросов"
check_profiles test-builder "Конструктор"
check_profiles test-publication "Публикации и предпросмотр"
check_profiles test-attempt "Попытки"
check_profiles test-assignment "Назначения тестов"
check_profiles test-player "Проигрыватель Portal"
check_profiles test-result "Результаты тестирования"
check_profiles test-analytics "Аналитика тестирования"
