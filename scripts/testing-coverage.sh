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
            if (NF != 3 || $2 !~ /^[0-9]+$/ || $3 !~ /^[0-9]+$/) {
                print "Некорректные счётчики Go для " path[1] > "/dev/stderr"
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
            for (i = 1; i <= n; i++) required[names[i]] = 1
            n = split(files, names, " ")
            for (i = 1; i <= n; i++) stage[names[i]] = 1
        }
        # Node пишет LH перед LF. Проверяем оба счётчика в конце записи.
        $1 == "SF" { file = $2; lines = hits = -1 }
        $1 == "LF" && $2 ~ /^[0-9]+$/ { lines = $2 + 0 }
        $1 == "LH" && $2 ~ /^[0-9]+$/ { hits = $2 + 0 }
        $1 == "end_of_record" && (file in required) {
            delete required[file]
            if (lines <= 0 || hits < 0 || hits > lines) {
                print "Некорректные счётчики LCOV для " file > "/dev/stderr"
                invalid = 1
                next
            }
            if (file in stage) {
                total += lines
                covered += hits
            }
        }
        END {
            for (file in required) print "В профиле отсутствует " file > "/dev/stderr"
            if (invalid || length(required) || !total) exit 1
            printf "%s JavaScript: %d из %d строк (%.2f%%)\n", title, covered, total, 100 * covered / total
            if (100 * covered < 80 * total) exit 1
        }
    ' "$2"
}
