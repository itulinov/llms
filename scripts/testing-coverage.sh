# Общая проверка покрытия модулей тестирования.
# Скрипт вызова задаёт обязательные файлы server и client. Общие файлы
# shared_server и shared_client тоже должны присутствовать в отчётах,
# но не участвуют в расчёте порога.
check_server_coverage() (
    local title=$1 reports
    : "${AUTH_TEST_DATABASE_URL:?Нужен изолированный стенд PostgreSQL 17}"
    reports=$(mktemp -d)
    trap 'rm -rf "$reports"' EXIT

    (
        cd api
        if [[ -n ${required_go_groups[*]-} ]]; then
            go test -race -count=1 -v -coverprofile="$reports/go.cover" ./... >"$reports/go.log" 2>&1 || {
                cat "$reports/go.log" >&2
                exit 1
            }
            check_go_groups "$reports/go.log"
        else
            go test -race -count=1 -coverprofile="$reports/go.cover" ./...
        fi
    )
    check_go_coverage "$title" "$reports/go.cover"
)

# Общий PASS пакета возможен и при пропуске интеграционных тестов.
check_go_groups() {
    awk -v groups="${required_go_groups[*]}" '
        BEGIN {
            n = split(groups, names)
            for (i = 1; i <= n; i++) required[names[i]] = 1
        }
        $1 == "---" && $2 == "PASS:" { passed[$3] = 1 }
        $1 == "---" && $2 == "SKIP:" {
            for (group in required) {
                if ($3 == group || index($3, group "/") == 1) {
                    print "Пропущена проверка Go: " $3 > "/dev/stderr"
                    invalid = 1
                    break
                }
            }
        }
        END {
            for (group in required) {
                if (!(group in passed)) {
                    print "Нет PASS для " group > "/dev/stderr"
                    invalid = 1
                }
            }
            if (invalid) exit 1
            printf "Проверены обязательные группы Go: %d\n", n
        }
    ' "$1"
}

check_module_coverage() {
    check_server_coverage "$1"
    check_client_coverage "$@"
}

check_client_coverage() (
    local title=$1 reports file
    local -a includes=()
    shift
    reports=$(mktemp -d)
    trap 'rm -rf "$reports"' EXIT
    for file in "${client[@]}" "${shared_client[@]}"; do
        includes+=("--test-coverage-include=$file")
    done
    # Встроенный порог Node учитывает и общие файлы. Применяем порог
    # только к строкам модуля в check_js_coverage.
    node --test --experimental-test-coverage "${includes[@]}" \
        --test-reporter=tap --test-reporter-destination="$reports/node.tap" \
        --test-reporter=lcov --test-reporter-destination="$reports/js.info" "$@" || {
            cat "$reports/node.tap" >&2
            exit 1
        }
    if ! awk '/^# tests / { total = $3 } /^# pass / { passed = $3 } END { exit !(total > 0 && passed == total) }' "$reports/node.tap"; then
        grep -E '^# (tests|pass|skipped|todo) |# (SKIP|TODO)' "$reports/node.tap" >&2
        echo "Не все проверки Node выполнены" >&2
        exit 1
    fi
    grep '^# pass ' "$reports/node.tap"
    check_js_coverage "$title" "$reports/js.info"
)

# Второй столбец профиля Go содержит число операторов в блоке,
# третий — число выполнений блока. Учитываем каждый оператор один раз.
check_go_coverage() {
    awk -v title="$1" -v files="${server[*]}" -v shared="${shared_server[*]}" '
        BEGIN {
            n = split(files " " shared, names)
            for (i = 1; i <= n; i++) {
                file = "corporate-lms/api/" names[i] ".go"
                if (file in tracked) {
                    print "Повтор файла в составе покрытия Go: " file > "/dev/stderr"
                    invalid = 1
                }
                tracked[file] = required[file] = 1
            }
            n = split(files, names)
            for (i = 1; i <= n; i++) stage["corporate-lms/api/" names[i] ".go"] = 1
        }
        NR == 1 || $1 == "mode:" {
            if (NR != 1 || $0 !~ /^mode: (set|count|atomic)$/) {
                print "Некорректный заголовок профиля Go: " $0 > "/dev/stderr"
                invalid = 1
            }
            mode = $2
            next
        }
        {
            parts = split($1, path, ":")
            split(path[2], pos, /[.,]/)
            if (NF != 3 || parts != 2 || path[1] == "" ||
                path[2] !~ /^[1-9][0-9]*\.[1-9][0-9]*,[1-9][0-9]*\.[1-9][0-9]*$/ ||
                pos[1] > pos[3] || (pos[1] == pos[3] && pos[2] > pos[4]) ||
                (pos[1] == pos[3] && pos[2] == pos[4] && $2 > 0) ||
                $2 !~ /^[0-9]+$/ || $3 !~ /^[0-9]+$/ || (mode == "set" && $3 > 1)) {
                print "Некорректный блок Go для " path[1] > "/dev/stderr"
                invalid = 1
                next
            }
            if (!(path[1] in tracked)) next
            if (seen[$1]++) {
                print "Повтор блока Go: " $1 > "/dev/stderr"
                invalid = 1
                next
            }
            if ($2 > 0) delete required[path[1]]
            if (path[1] in stage) {
                total += $2
                if ($3 > 0) covered += $2
            }
        }
        END {
            for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
            if (invalid || length(required) || !total) exit 1
            printf "%s Go: %d из %d операторов (%.2f%%)\n", title, covered, total, 100 * covered / total
            if (100 * covered < 80 * total) exit 1
        }
    ' "$2"
}

# В отчёте LCOV от Node считаем выполненные строки только в файлах модуля.
check_js_coverage() {
    awk -F: -v title="$1" -v files="${client[*]}" -v shared="${shared_client[*]}" '
        BEGIN {
            n = split(files " " shared, names, " ")
            for (i = 1; i <= n; i++) {
                file = names[i]
                if (file in tracked) {
                    print "Повтор файла в составе покрытия JavaScript: " file > "/dev/stderr"
                    invalid = 1
                }
                tracked[file] = required[file] = 1
            }
            n = split(files, names, " ")
            for (i = 1; i <= n; i++) stage[names[i]] = 1
            file = ""
        }
        $1 == "SF" {
            if (file != "") {
                print "Незаконченная запись LCOV для " file > "/dev/stderr"
                invalid = 1
            }
            file = $2
            if (NF != 2 || file == "" || ((file in tracked) && !(file in required))) {
                print "Некорректная или повторная запись LCOV для " file > "/dev/stderr"
                invalid = 1
            }
            lines = hits = -1
            counted = executed = 0
            next
        }
        ($1 == "TN" && file == "") || NF == 0 { next }
        file == "" {
            print "Строка LCOV вне записи: " $0 > "/dev/stderr"
            invalid = 1
            next
        }
        !(file in tracked) {
            if ($1 == "end_of_record") file = ""
            next
        }
        # Счётчики функций и ветвей не входят в покрытие строк.
        $1 ~ /^(FN|FNDA|FNF|FNH|BRDA|BRF|BRH)$/ { next }
        $1 == "DA" {
            if (NF != 2 || $2 !~ /^[1-9][0-9]*,[0-9]+$/) {
                print "Некорректная строка LCOV для " file > "/dev/stderr"
                invalid = 1
                next
            }
            split($2, entry, ",")
            if (seen[file, entry[1]]++) {
                print "Повтор строки LCOV для " file ": " entry[1] > "/dev/stderr"
                invalid = 1
            }
            counted++
            if (entry[2] > 0) executed++
            next
        }
        # Node пишет LH перед LF. Оба порядка допустимы, повторы нет.
        $1 == "LF" || $1 == "LH" {
            if (NF != 2 || $2 !~ /^[0-9]+$/ ||
                ($1 == "LF" ? lines : hits) >= 0) {
                print "Некорректный или повторный счётчик " $1 " для " file > "/dev/stderr"
                invalid = 1
            }
            if ($1 == "LF") lines = $2 + 0
            else hits = $2 + 0
            next
        }
        $1 == "end_of_record" {
            delete required[file]
            if (NF != 1 || lines <= 0 || counted != lines || executed != hits) {
                print "Некорректные счётчики LCOV для " file > "/dev/stderr"
                invalid = 1
            } else if (file in stage) {
                total += lines
                covered += hits
            }
            file = ""
            next
        }
        {
            print "Неизвестная строка LCOV для " file ": " $0 > "/dev/stderr"
            invalid = 1
        }
        END {
            if (file != "") {
                print "Незаконченная запись LCOV для " file > "/dev/stderr"
                invalid = 1
            }
            for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
            if (invalid || length(required) || !total) exit 1
            printf "%s JavaScript: %d из %d строк (%.2f%%)\n", title, covered, total, 100 * covered / total
            if (100 * covered < 80 * total) exit 1
        }
    ' "$2"
}
