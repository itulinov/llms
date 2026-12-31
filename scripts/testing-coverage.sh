# Общая проверка банка вопросов, конструктора, публикаций, прохождений и назначений.
# Скрипт вызова задаёт обязательные файлы server и client. Общие файлы
# shared_server и shared_client тоже должны присутствовать в отчётах,
# но не могут повысить итоговый процент проверяемого модуля.
check_server_coverage() (
    local title=$1 reports
    : "${AUTH_TEST_DATABASE_URL:?Нужен изолированный стенд PostgreSQL 17}"
    reports=$(mktemp -d)
    trap 'rm -rf "$reports"' EXIT

    (
        cd api
        go test -race -count=1 -coverprofile="$reports/go.cover" ./...
    )
    check_go_coverage "$title" "$reports/go.cover"
)

check_module_coverage() (
    local title=$1 reports file
    local -a includes=()
    shift
    check_server_coverage "$title"
    reports=$(mktemp -d)
    trap 'rm -rf "$reports"' EXIT
    for file in "${client[@]}" "${shared_client[@]}"; do
        includes+=("--test-coverage-include=$file")
    done
    node --test --experimental-test-coverage --test-coverage-lines=80 "${includes[@]}" \
        --test-reporter=spec --test-reporter-destination=stdout \
        --test-reporter=lcov --test-reporter-destination="$reports/js.info" "$@"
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
        {
            split($1, path, ":")
            if (!(path[1] in tracked)) next
            if (NF != 3 || $1 !~ /:[0-9]+\.[0-9]+,[0-9]+\.[0-9]+$/ ||
                $2 !~ /^[0-9]+$/ || $3 !~ /^[0-9]+$/) {
                print "Некорректный блок Go для " path[1] > "/dev/stderr"
                invalid = 1
                next
            }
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

# Встроенный порог Node проверяет общий итог. По LCOV отдельно
# проверяем число выполненных строк только в файлах модуля.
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
            if (file in tracked) {
                print "Незаконченная запись LCOV для " file > "/dev/stderr"
                invalid = 1
            }
            file = $2
            if ((file in tracked) && (NF != 2 || !(file in required))) {
                print "Некорректная или повторная запись LCOV для " file > "/dev/stderr"
                invalid = 1
            }
            lines = hits = -1
            next
        }
        !(file in tracked) { next }
        # Node пишет LH перед LF. Оба порядка допустимы, повторы нет.
        $1 == "LF" || $1 == "LH" {
            if (NF != 2 || $2 !~ /^[0-9]+$/ ||
                ($1 == "LF" ? lines : hits) >= 0) {
                print "Некорректный или повторный счётчик " $1 " для " file > "/dev/stderr"
                invalid = 1
            }
            if ($1 == "LF") lines = $2 + 0
            else hits = $2 + 0
        }
        $1 == "end_of_record" {
            delete required[file]
            if (NF != 1 || lines <= 0 || hits < 0 || hits > lines) {
                print "Некорректные счётчики LCOV для " file > "/dev/stderr"
                invalid = 1
            } else if (file in stage) {
                total += lines
                covered += hits
            }
            file = ""
        }
        END {
            for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
            if (invalid || length(required) || !total) exit 1
            printf "%s JavaScript: %d из %d строк (%.2f%%)\n", title, covered, total, 100 * covered / total
            if (100 * covered < 80 * total) exit 1
        }
    ' "$2"
}
