# llms

Система управления обучением (LMS), созданная с использованием Go, React,
PostgreSQL и Docker.

Проект находится в стадии активной разработки.

## Запуск на сервере

1. Установите Git, Docker Engine и плагин Docker Compose. Убедитесь, что
   `docker compose version` работает и у пользователя есть доступ к Docker.

2. Склонируйте репозиторий и перейдите в его корень:

   ```bash
   git clone <URL_репозитория> lms
   cd lms
   ```

3. Создайте файл `.env` с паролем PostgreSQL:

   ```bash
   umask 077
   printf 'DB_PASSWORD=%s\n' "$(openssl rand -hex 32)" > .env
   ```

   Для генерации пароля нужен OpenSSL. Выполняйте этот шаг только при первом
   запуске: изменение `.env` не меняет пароль в уже созданной БД.

4. Соберите и запустите сервисы, затем примените миграции:

   ```bash
   docker compose up -d --build --wait
   ./scripts/migrate.sh
   ```

5. Проверьте состояние:

   ```bash
   docker compose ps
   curl http://localhost:8083/health
   ```

   Ожидаемый ответ: `{"database":"connected","status":"ok"}`.
   Портал доступен по `http://<IP_сервера>:8081`, админка —
   по `http://<IP_сервера>:8082`. Разрешите доступ к нужным портам в сетевых
   правилах сервера. API опубликован на порту `8083`.

Логи: `docker compose logs --tail=100`. Остановка: `docker compose down`.
Данные PostgreSQL сохраняются в томе `pgdata`; не используйте `down -v`,
если их нужно сохранить. Миграции автоматически при старте не запускаются.

## License

This project is source-available under the Apache
License, Version 2.0, subject to the Commons Clause
License Condition v1.0.

Internal use, including use within commercial
organizations, is permitted.

Selling the LMS itself or offering a paid service
whose value derives substantially from its
functionality is not permitted without separate
authorization from the copyright holder.

See [LICENSE](LICENSE) for the full legal terms.

## Серверная авторизация

Перед пересборкой API добавьте в локальный `.env` (не коммитить):

```dotenv
AUTH_COOKIE_SECURE=false
AUTH_ALLOWED_ORIGINS=http://localhost:8081,http://localhost:8082
AUTH_SESSION_TTL=12h
AUTH_TRUSTED_PROXIES=
```

Origins обязательны и включают схему и порт. Для доступа по IP сервера замените
localhost; для Vite добавьте его origin. Production требует HTTPS и
`AUTH_COOKIE_SECURE=true`. Cookie общая для портов одного хоста, но не для
разных хостов (например localhost и IP VirtualBox).

Внешние маршруты: `POST /api/auth/login` (JSON login/password),
`GET /api/auth/me`, `POST /api/auth/logout` (можно без тела),
`GET /api/admin/health` (роль admin). Изменяющие запросы требуют разрешённый
Origin, запросы с телом — application/json. Публичный `/health` сохранён.
Прокси Admin и Portal удаляют `/api/`; формы входа используют общий Go API.
Первого администратора создавайте служебной командой ниже, без ручных INSERT.

По умолчанию forwarded-заголовкам доверия нет. Для корректного IP-limiter за
Nginx задайте AUTH_TRUSTED_PROXIES списком точных доверенных CIDR через запятую.
Не доверяйте всей сети без необходимости: клиенты из доверенной сети смогут
влиять на определение адреса. Разбирается X-Forwarded-For справа налево.
Limiter хранится в памяти одного API и сбрасывается при перезапуске;
сессии хранятся в PostgreSQL и сохраняются после перезапуска.

```bash
cd api
go test -race ./...
go build ./...
# URL служебной тестовой PostgreSQL с правом CREATE DATABASE:
AUTH_TEST_DATABASE_URL='postgres://user:password@host/postgres' go test -race -run TestPostgresSessions -v
```

Интеграционный тест создаёт отдельную БД со случайным именем, затем удаляет её;
при отсутствии AUTH_TEST_DATABASE_URL он явно пропускается.

## Служебные команды авторизации

После пересборки и запуска API:

```bash
docker compose exec api /app/server create-admin --login admin
```

Введите пароль (12–128 Unicode-символов) дважды; ввод скрыт. Не используйте
`exec -T`: требуется терминал. Пароль нельзя передать аргументом или через pipe.
Команда создаёт активного администратора без кадровой карточки и отказывает,
если уже существует любой администратор, включая заблокированного.
Конкурирующие процессы защищены транзакционной advisory-блокировкой.

```bash
docker compose exec -T api /app/server cleanup-sessions
```

Очистка удаляет только просроченные сессии, печатает количество удалённых записей
и допускает повторные запуски. Её можно запускать периодически вручную или из
планировщика; действующие сессии не затрагиваются. Обе команды используют PG*
из окружения контейнера, не требуют AUTH_* и не запускают HTTP-сервер.

## Вход в Admin и Portal

Оба интерфейса проверяют `/api/auth/me`, поддерживают вход и выход.
Admin допускает только роль admin; Portal — admin и employee.
Cookie общая для портов одного хоста: `http://IP:8081` и `http://IP:8082`.
`localhost` и IP — разные хосты, общей сессии между ними нет.
После выхода другая вкладка обновляет состояние при возвращении в фокус.
Сеть и HTTP 503 показываются как временная недоступность, а не завершение сессии.

```bash
docker compose up -d --build api admin portal
# Если первый администратор ещё не создан:
docker compose exec api /app/server create-admin --login admin
```

Для Vite: добавьте `http://localhost:5173` (или фактический адрес браузера)
в AUTH_ALLOWED_ORIGINS, пересоздайте API, затем запустите `npm run dev` из admin.
Vite проксирует /api/ в localhost:8083; Portal локально обслуживается через Compose.

Локальные проверки:

```bash
node --test tests/auth.test.mjs
cd admin
npm install --package-lock=false
npm run build
npx playwright install firefox
cd ..
node tests/auth-browser.mjs
```

Playwright — только dev-зависимость; браузерные тесты подменяют API и не работают
с рабочими accounts. После git pull на сервере выполните Docker-сборку,
отложенные PostgreSQL/CLI-тесты в изолированной БД и проверку в Firefox:
вход администратора → обновление → Portal на том же хосте → выход →
возврат в Admin. Проверьте также запрещённый доступ сотрудника к Admin.

## Сотрудники и учётные записи (этап 05)

В Admin раздел «Сотрудники» поддерживает поиск, фильтр статуса, создание и
редактирование основных кадровых полей. Карточка использует updated_at для
защиты от потери изменений: конфликт 409 требует загрузить актуальную версию.
Кадровый логин, data и должности редактор не меняет.

Доступ employee создаётся в карточке. Блокировка, увольнение и новый пароль
отзывают все сессии. Возврат в штат включает доступ даже после ручной блокировки;
интерфейс предупреждает об этом. Разблокировка уволенного отдельно запрещена.
Создание admin и смена роли через интерфейс не поддерживаются.

API: GET/POST /api/admin/collaborators, GET/PUT /api/admin/collaborators/{id},
POST .../{id}/account, PUT .../{id}/account/status, POST .../{id}/account/password.
Все endpoints требуют admin. Новый SQL не нужен.

Проверки: `go test -race ./...` из api (с AUTH_TEST_DATABASE_URL также проверяется
жизненный цикл сотрудника в отдельной БД); после сборки Admin:
`node tests/employees-browser.mjs`.

### Перед первым рабочим развёртыванием этапа 05

Создайте backup в исключённом из Git каталоге:

```bash
umask 077
mkdir -p backups
docker compose exec -T db pg_dump -U lms -d lms -Fc > backups/before-stage05.dump
# Проверить восстановлением в отдельную пустую БД:
docker compose exec -T db createdb -U lms lms_backup_verify_stage05
docker compose exec -T db pg_restore -U lms -d lms_backup_verify_stage05 --exit-on-error < backups/before-stage05.dump
docker compose exec -T db psql -U lms -d lms_backup_verify_stage05 -c 'SELECT count(*) FROM collaborators; SELECT count(*) FROM accounts;'
docker compose exec -T db dropdb -U lms lms_backup_verify_stage05
```

Если любое действие завершается ошибкой, остановите развёртывание и разберите
причину; не используйте рабочую lms как цель pg_restore. После проверки backup
выполните `docker compose up -d --build api admin`, затем проверьте реальный цикл
создания сотрудника, входа, увольнения и восстановления через Firefox.

## Оргструктура и должности (этап 06)

Admin → «Оргструктура»: организации, дерево подразделений, штатные единицы.
На широком экране используются три колонки, на мобильном — последовательные
экраны с возвратом. Центры затрат и типовые должности в редактор не включены.

Создайте организацию, подразделение и вакантную должность. В карточке должности
найдите работающего сотрудника и закрепите его. Кадровая дата необязательна;
пустая дата означает текущую дату PostgreSQL. Дата может предшествовать приёму:
дополнительные кадровые ограничения не вводились.

Карточка сотрудника содержит должности, выбор/снятие основной и историю.
PostgreSQL автоматически делает единственную должность основной и очищает
основную при откреплении. История хранит снимки названий и сортируется по
последовательности регистрации event_seq, отдельно от кадровой даты.
Закрытие подразделения или должности не выполняет каскадных кадровых операций;
увольнение также не открепляет должности. Для замены сотрудника на вакансии
сначала явно открепите прежнего.

API под /api/admin: orgs, subdivisions, positions (GET/POST и GET/PUT по UUID),
POST positions/{id}/assign и /unassign; GET collaborators/{id}/positions,
PUT collaborators/{id}/main-position, GET collaborators/{id}/position-history.
PUT и кадровые действия требуют точный updated_at. Конфликт 409 требует обновления.

```bash
# Из api, с доступным изолированным PostgreSQL:
AUTH_TEST_DATABASE_URL='postgres://user:password@host/postgres' go test -race -count=1 -v ./...
# Из корня после сборки Admin:
node tests/structure-browser.mjs
```

Новая миграция не нужна. Перед рабочей поставкой повторите процедуру backup и
проверки восстановления из раздела этапа 05, используя новое имя dump/проверочной БД.
Затем пересоберите api и admin и проверьте кадровый цикл в Firefox на сервере.
Локальные тесты PostgreSQL не заменяют серверную приёмку Docker/Nginx.

## Трёхблочная админка (этап 07)

Навигация: раздел LMS → сущность → таблица. Доступны сотрудники, организации,
подразделения и должности; курсы, тесты и опросы пока показывают заглушки.
Карточка открывается нативным полноэкранным dialog; фон недоступен.
Сохранение оставляет карточку открытой, обновляя таблицу с текущими фильтрами.
Поиск/фильтры/страницы сохраняются отдельно для каждой таблицы до перезагрузки.
Escape и закрытие учитывают несохранённые изменения. После закрытия фокус
возвращается к строке, а если она исчезла — к кнопке «Новая запись».

Списки оргструктуры поддерживают q по названию/коду, буквальные % и _;
должности — org_id и subdivision_id (несовместимая пара даёт 400).
Отображаемые названия связей включены в API. Выбор связей использует серверный
поиск и страницы по 25 вариантов. На мобильном таблица прокручивается внутри
своего контейнера, меню сущностей раскрывается отдельно.

Проверки после сборки Admin: `node tests/workspace-browser.mjs`,
`node tests/structure-browser.mjs`, `node tests/employees-browser.mjs`,
`node tests/auth-browser.mjs`. Go/PostgreSQL — прежняя команда с
AUTH_TEST_DATABASE_URL. Новая миграция не нужна. Серверное обновление:
`docker compose up -d --build api admin`; затем проверить поиск, карточки,
сохранение и кадровые операции в Firefox.

## Единый поиск и взаимодействие (этап 08)

Первая панель содержит только иконки с подсказками, кадровая иконка называется
«Сотрудники». Во второй панели статичный заголовок «Оргструктура», меню всегда
раскрыто. Иконки и пункты реагируют на hover, активное состояние выделено отдельно.
Над каждой таблицей одно поле поиска; фильтры и ручное обновление убраны.
Поиск серверный по всей текущей карточке, включая дополнительные JSON-значения,
даты, русские статусы и названия связанных объектов. Секреты авторизации,
названия JSON-ключей и события кадровой истории не участвуют. Даты поддерживают
ISO и ДД.ММ.ГГГГ. Ввод отправляется после паузы 300мс, поиск и страница сохраняются
отдельно для каждой сущности. API-фильтры оставлены для совместимости.
Карточка открывается двойным кликом по любой части строки, Enter с клавиатуры;
на touch — отдельной командой после выбора строки. Одинарный клик только выбирает.
Проверки: Go -race с AUTH_TEST_DATABASE_URL; tests/workspace-browser.mjs и
остальные Firefox-регрессии после сборки Admin. Миграция не нужна.

## Оркестратор Codex

Установите общее ядро командой `uv tool install --editable ../Orchestrator`. Запустите из корня проекта диагностику и аудит.

```bash
team config
team doctor
team audit "Проверь соответствие API сотрудников формам Admin"
```

Общие параметры описаны в `../Orchestrator/config.toml`. Для этого проекта задавайте отличия в [профиле LLMS](.orchestrator/project.toml). Команда `team config` показывает результат объединения.

Запускайте `team develop` из чистой рабочей копии на вершине локальной `main`. По умолчанию после успешной приёмки команда создаёт локальный коммит и обновляет `main` без push. Общие команды и восстановление задач описаны в README репозитория Orchestrator.

### Проверки LMS

Для локального стенда в Linux нужны rootless Podman и Docker Compose. Из корня репозитория один раз выполните следующие команды.

```bash
mise install go@1.24.13
(cd api && mise exec go@1.24.13 -- go mod download)
(cd admin && npm install --no-package-lock && npx playwright install firefox)
podman pull docker.io/library/postgres:17-alpine
mkdir -p target/llms-team
touch target/llms-team/podman
team doctor
```

Убедитесь, что Go есть в PATH при запуске team. Если используете mise, выберите установленную версию для своего окружения. Файл target/llms-team/podman включает автоматический стенд только в этой рабочей копии. Для отключения уберите этот файл.

Когда проверкам нужна БД, профиль создаёт отдельный проект Compose через временный сокет Podman. PostgreSQL хранит данные в памяти и слушает случайный порт на 127.0.0.1. Профиль генерирует пароль на время запуска, передаёт URL только интеграционному тесту и после проверок удаляет стенд. Не требуется менять системный Docker или настройки оболочки. Если задана хотя бы одна из переменных AUTH_TEST_DATABASE_URL или LLMS_TEAM_DB, даже пустая, применяется ручная настройка из таблицы.

Координатор выбирает обязательные проверки по изменённым файлам. TESTER может дополнить их строками `CHECK: ключ` или `OPTIONAL: ключ`. Обязательная проверка имеет приоритет. Неизвестные сценарии остаются для ручной проверки.

| Ключи | Подготовка |
|---|---|
| api.test, api.build | Go с поддержкой race, локальный кеш модулей, доступный компилятор C |
| api.integration | AUTH_TEST_DATABASE_URL для отдельного тестового PostgreSQL с правом CREATE DATABASE. Требуется явный PASS TestPostgresSessions |
| db.schema, db.auth | Заранее запущенный тестовый Compose-сервис db и переменная LLMS_TEAM_DB=1 |
| auth.node | Node.js 22 |
| admin.build | Предварительно выполните npm install в admin |
| browser.auth, browser.employees, browser.structure, browser.workspace | Там же выполните npx playwright install firefox. Перед запуском собирается Admin |
| team.test | Python, Git |

Проверки приложения выполняются локально от текущего пользователя во временной копии исходников с общей папкой admin/node_modules. Команда team test запускается из исходного Git-репозитория. Это не системная песочница. Файлы .env не копируются. Не включайте проверки БД на рабочем сервере. Скрипты используют временные базы, включая фиксированные lms_check_schema и lms_check_migr. Не запускайте их параллельно. Оркестратор не запускает миграции рабочей БД и не удаляет тома.
