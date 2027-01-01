# Карта репозитория LMS

Описание проверено по исходникам 31 декабря 2026 года. При изменении архитектуры,
команд или модели данных обновляй этот файл. Фактическое поведение определяют
исходники и конфигурация; это стартовый контекст для новой сессии агента.

## Назначение и текущее состояние

Corporate LMS — разрабатываемая корпоративная система управления обучением.
Стек: Go, React, PostgreSQL и Docker Compose. Интерфейс и комментарии в основном
на русском языке.

Реализованы раздельная авторизация Admin и Portal, служебные CLI-команды,
кадровые справочники, оргструктура, управление доступом, банк вопросов
и конструктор тестов. В Admin доступны «Персонал» и «Тестирование»
со справочниками «База вопросов», «Тесты», «Назначения» и «Результаты».
«Курсы» и «Опросы» пока показывают заглушки. В карточке теста доступны
публикация сохранённой редакции, история, восстановление версий
и полноэкранный предпросмотр с расчётом результата.
Поддерживаются вопросы версий 1 и 2, условия сравнения, повторные попытки
на вопрос, индивидуальные таймеры, подсказки и объяснения в разборе.
На [этапе 15](#этап-15-расширенный-конструктор-и-повторные-прохождения)
добавлены абсолютные пороги, диагностика, карта вопросов, индивидуальные
лимиты ответов и повторные прохождения одного временного назначения.
На [этапе 16](#этап-16-постоянные-прохождения) внутренние операции Go
сохраняют и восстанавливают попытки, ответы и результаты по существующему
назначению. На [этапе 17](#этап-17-управление-назначениями-тестов) миграция
014 добавляет журнал операций, связи повторных назначений и исторические
сроки попыток. Административный API поддерживает выбор теста,
индивидуальное, повторное и массовое назначение, изменение доступности до
запуска, продление сроков, отмену, чтение списка, карточки и истории операций.
На [этапе 18](#этап-18-проигрыватель-тестов-в-portal) после входа в Portal
раздел «Мои тесты» показывает личный список назначений,
сроки и доступность. Действие «Назначить себе тест» открывает поиск по
названию и подтверждение последней публикации. Инструкция закреплённой версии
доступна из списка и после самостоятельного назначения без запуска попытки.
Для команд прохождения и разрешённой сводки результата API использует отдельный POST.
Полноэкранный проигрыватель Portal поддерживает шесть редакторов ответов,
карту вопросов, переходы между разделами и продолжение с сохранённой позиции.
Таймеры теста, раздела и вопроса сверяются с сервером при наступлении срока,
возврате на вкладку и восстановлении связи. После попытки Portal показывает
сообщение публикации и разрешённую сводку. Между попытками доступны отсчёт
до повторного запуска и окончательное завершение назначения.
В Admin карточка назначения открывается через RecordDialog из справочника,
карточки теста или сотрудника. Из теста доступны индивидуальная и массовая
выдача по последней публикации с возможностью выбрать предыдущую версию.
Из карточки действующего сотрудника доступно индивидуальное назначение.
Действие «Массовое назначение» открывает выбор публикации и получателей,
предварительный расчёт и подтверждение количества назначений. Из результата
можно открыть справочник с фильтром по операции.
На [этапе 19](#этап-19-результаты-и-протоколы-тестирования) административные
`GET /admin/test-results` и `GET /admin/test-results/{id}` выдают список
и карточку завершённого назначения, включая аннулированные результаты.
`GET /admin/test-results/{id}/attempts` возвращает историю запусков по страницам,
а `GET /admin/test-results/{id}/attempts/{attempt_id}` — выбранную попытку
и сохранённые результаты разделов.
`GET /admin/test-results/{id}/attempts/{attempt_id}/questions` возвращает
протокол вопросов по фактической выдаче с решениями и обратной связью.
Поддерживает `section_id`, `limit` и `offset`. Доступен и для незасчитанной
попытки после окончательного завершения назначения.
`GET /admin/test-results/{id}/attempts/{attempt_id}/questions/{item_id}/events`
возвращает историю ответов на выданный вопрос в порядке `sequence_number`.
Поддерживает `limit` и `offset`. Номер расходуемой отправки `attempt_number`
равен `null` при лимите 1, очистке и переносе со схемы 012.
`POST /admin/test-results/{id}/invalidate` однократно аннулирует результат
завершённого назначения, в том числе после истечения `valid_until`.
Передавай UUID операции в заголовке `Idempotency-Key`, а в теле запроса
указывай `revision` и непустую причину `reason`.
При потере подтверждения повтори запрос с тем же ключом и исходной редакцией.
`GET /admin/test-assignments/{id}/history` возвращает для `invalidate` причину
и `accepted_revision`. Для аннулирования до 015 сведения из назначения
и текущий логин автора доступны в `legacy_invalidation` отдельно от `items`
и не входят в `total`.
В Portal `GET /portal/test-assignments/{id}/result` возвращает разрешённый
итог собственного завершённого назначения. Подмаршрут `/attempts` выдаёт
сводки попыток, а `/review` — разбор засчитанной попытки с фильтром
`section_id`. Оба поддерживают `limit` и `offset`. Если результат скрыт
или аннулирован, доступно только сообщение, оба подмаршрута возвращают 404.
В Admin из справочника «Результаты» открывается карточка завершённого
назначения. В ней доступны кадровый снимок, итог, ссылки на актуальные
карточки сотрудника, теста и назначения, история попыток и результаты
разделов. История открывается на странице засчитанной попытки.
В протоколе ответов можно выбрать раздел и раскрыть разбор выданного вопроса.
Для шести типов вопросов показаны ответ сотрудника, решение, обратная связь,
временные отметки и история отправок и очисток. Вопросы и события читаются
отдельными страницами по 50 записей. Если при переносе не сохранился порядок
вариантов, в ответах и решениях остаются известные UUID.
Действие «Аннулировать результат» доступно и после истечения срока действия.
После обрыва «Повторить запрос» использует исходный ключ и тело, а после
подтверждения повторяет только GET. При конфликте причина сохраняется до
явного обновления карточки. После истечения сессии продолжить операцию
может тот же администратор. В истории результата и назначения аннулирования
до миграции 015 показаны отдельно от записей журнала.
В сохранённой карточке теста доступна вкладка «Результаты», в карточке
сотрудника — «Результаты тестирования». В завершённом назначении действие
«Открыть результат» доступно и после аннулирования.
В Portal действие «Посмотреть результат» доступно из «Моих тестов» и после
окончательного завершения назначения в проигрывателе. На странице результата
доступны разрешённые сводки попыток, итоги разделов и разбор засчитанной
попытки. Для скрытого и аннулированного итога остаётся только сообщение.
Возврат к списку открывает исходную страницу и восстанавливает фокус
на кнопке назначения.

На этапе 20 в Admin доступен `POST /admin/test-analytics/report`.
Для `assignments` доступны показатели выдачи, прохождения, доступности
и просрочек по `status`, `availability`, `source_type` или `issuance`.
Фильтр `filters.availability` действует до расчёта итогов и страниц.
Массовая операция и получатели считаются отдельно. Самостоятельная
и массовая выдача могут быть повторными. При нулевом знаменателе доля
равна `null`. Для `results` доступны успешность, диагностика, оценки, баллы
и длительность по `outcome`, `validity`, `grade`, `max_score`, `percent_bin`
или `duration_bin`. Группировка `max_score` показывает распределение возможных
максимумов. Показатель `max_score` внутри строки даёт наибольший набранный балл.
Для гистограммы процентов можно передать `filters.percent_bounds`.
По умолчанию учитываются действующие и истёкшие результаты.
Для отдельного отчёта по аннулированным укажи `filters.validity=invalidated`.
Доля аннулирований рассчитывается до отбора по действительности.
Период полуоткрытый, параметры передаются в теле JSON.
Для `attempts` доступны группировки `attempt_number`, `attempt_count`,
`finish_reason`, `percent_bin` и `duration_bin`. В `launches` входят и запуски
отменённых назначений или назначений с аннулированным результатом.
Для баллов, длительности и успешности по умолчанию берутся все завершённые
попытки окончательных результатов (`attempt_scope=all_completed`).
Режим `credited` оставляет только окончательный зачёт в этих показателях.
Показатель `attempt_count` считает уникальные итоговые назначения в группе.
При `period.basis=event` запуски отбираются по началу попытки, итоговые
показатели — по завершению назначения. Для границ отдельного запуска укажи
`attempt_started_at` или `attempt_finished_at`. Фильтры `due_at` и `has_due`
проверяют `effective_due_at` самого запуска. Для `average_change` сравниваются
первая и последняя завершённые попытки за всю историю выбранного назначения.
Отчёт `sections` группирует сохранённые итоги по `test_version_id` и `section_id`.
По умолчанию он учитывает засчитанные попытки. Для всех завершённых попыток
окончательных результатов передай `attempt_scope=all_completed`. При
`period.basis=event` применяется дата завершения назначения. Фильтр по вопросу
выбирает разделы с совпадением, а `issued` и `answered` учитывают всю выдачу
каждого выбранного раздела. Раздел без порога исключается из успешности,
неоткрытый при тайм-ауте — из длительности. В `excluded` причина
`legacy_missing_sections` показывает число попыток, закрытых до 013 без итогов
разделов. Для `sections` группировка по интервалам и `percent_bounds` недоступны.
Отчёт `questions` учитывает только фактическую выдачу окончательных результатов.
По умолчанию он группирует выдачи засчитанных попыток по `question_id` и
`question_revision`. Для всех завершённых попыток передай
`attempt_scope=all_completed`. Основание `event` использует дату завершения
назначения. При `group_by=placement` в `selection` входят `test_version_id`,
`section_id`, `item_id` и `max_score`. UUID и редакция вопроса при этом
находятся в самой строке. Фильтры вопроса ограничивают отдельные выдачи.
Фильтры `difficulty` и `min_sample` отбирают целые группы до расчёта общего
итога. Сложность показывает процент неправильных среди оценённых ответов.
При отсутствии оценок она равна `null`. Если оценено меньше десяти ответов,
в строке есть `small_sample`. На возможные пробелы в данных указывает `incomplete`.
Среднее время до последнего ответа измеряется в секундах. Взвешенный процент
учитывает только выдачи с известным баллом, включая нулевой.
Отчёты `employees`, `organizations`, `subdivisions`, `positions`, `tests`
и `publications` объединяют показатели выдачи и итогов по UUID. Отбор
по результату влияет на показатели знаний. Получатели неотменённых
назначений остаются в знаменателе `participant_rate` по дате выдачи.
У кадровой группы `staff_source` указывает источник названия. До запуска
приоритет у текущих сведений, среди снимков выбирается последний
по `started_at` и UUID назначения. Отсутствующая связь даёт отдельную
группу с `selection.missing=true`.
Для сравнения выпусков одного теста используй `previous_version`
и `limited_comparability`. Сравнение идёт в порядке номеров выбранных
версий до сортировки и пагинации. У публикации без результатов
разницы средних и успешности равны `null`. Поля `min_possible_score`
и `max_possible_score` задают диапазон максимальных баллов вариантов.
Для исторического поиска есть `POST /admin/test-analytics/options`.
Передай `report` из шести группировок выше либо `sections` или `questions`.
Доступны `q`, общие `filters`, `limit` и `offset`. Период необязателен.
Для сводки используй `POST /admin/test-analytics/summary`. Для динамики
передай `report=dynamics` и `metric` на `/admin/test-analytics/report`.
Оба запроса принимают `period.basis` со значением `assigned_at` или `event`,
границы `[from, to)` в RFC 3339, зону IANA в `timezone` и шаг `interval`
из `day`, `week`, `month`, `quarter`, `year`. Неделя начинается в понедельник.
При выборе дат передавай начало следующего местного дня как `to`.
Если полночь наступает дважды, границей служит первое её наступление.
Пропущенная при смене зоны дата не создаёт пустой интервал.
Предел ряда составляет 366 интервалов. В `series` сохраняется календарный
порядок при любой сортировке и странице `items`.
По событиям смотри `basis` каждого показателя. Доля завершения доступна
по дате выдачи. Истечение без запуска попадает в ряд событий по `due_at`
только после подтверждения статуса `expired`. Аннулирование учитывается
по `invalidated_at`, даже если завершение было раньше выбранного периода.
Временную границу наблюдений показывает `observed_to`. У неполной точки
есть `partial`, у будущей — `future` и `value=null`. Для сравнения используй
`previous_period` и `comparison`, для накопленных количеств — `cumulative`.
Итог за целые интервалы сравнивается с таким же числом предыдущих
календарных интервалов. Для произвольных границ берётся предшествующий
период той же длины по местным часам.
В сериях тестов, публикаций, организаций и подразделений отдельно показаны
десять крупнейших групп по числу результатов. Для оставшихся записей
строка «Остальные» с `other=true` пересчитывает успешность и число участников.
Детализация и экспорт пока не подключены.
Импорт WebSoft HCM ещё не реализован.

## Структура

| Путь | Назначение |
| --- | --- |
| `compose.yaml` | Четыре сервиса: `portal`, `admin`, `api`, `db`; сеть, порты, переменные и том БД |
| `portal/index.html`, `portal/style.css` | Статический портал без сборки, профиль, «Мои тесты», полноэкранный диалог прохождения и подтверждения |
| `portal/app.js`, `portal/self-assignment.js` | Профиль сотрудника, поиск открытых тестов, подтверждение публикации и повтор запроса после потери ответа |
| `portal/test-player/api.js`, `response.js`, `session.js` | Личный список, инструкция, семь команд прохождения, проверка ответов, локальный ввод и восстановление после обрыва или конфликта |
| `portal/test-player/assignments.js`, `introduction.js` | Страницы «Мои тесты», доступность, сроки, правила закреплённой публикации и разрешённые действия |
| `portal/test-player/answers.js`, `question.js` | Шесть редакторов ответов, подсказка, восстановление и очистка ввода, проверка формата и подготовка ответа для API |
| `portal/test-player/player.js`, `navigation.js` | Полноэкранный проигрыватель, карта и список позиций, переходы, отдельные отправки ответа и подтверждения |
| `portal/test-player/timers.js` | Отсчёт по `server_time` и `performance.now()`, сроки открытых вопросов раздела, планирование одной сверки `state` на ближайшей границе |
| `portal/test-player/completion.js` | Сообщение публикации, сводки последней и засчитанной попыток, доступность и сроки повторного запуска |
| `portal/test-results/api.js`, `response.js` | Три GET результата через `requestAssignment`, проверка полей сводки, страниц попыток и разбора шести типов вопросов. Точные числа читает `parsePlayerJSON` |
| `portal/test-results/session.js` | `createResultSession` хранит открытый результат и одну страницу подробностей в памяти. Передавай состояния `createAuth` в `onAuthChange`. После проверки того же сотрудника модель заново читает результат и разрешённую страницу |
| `portal/test-results/result.js`, `attempts.js` | Итог, состояние и срок действия, история попыток и разделы. Для баллов используй `totals` из проигрывателя. При открытии результата `app.js` запоминает смещение списка и закрывает проигрыватель |
| `portal/test-results/review.js`, `answers.js` | Фильтр раздела, выданные варианты, ответы, решения, условия и обратная связь. Попытки и вопросы читаются по 50 записей. Для оценки используй только сохранённый `is_correct` |
| `admin/src/App/` | React Admin: вход, роль администратора, меню и проверка API |
| `admin/src/AdminWorkspace/` | Разделы, списки справочников и открытие карточек |
| `admin/src/AdminWorkspace/RelatedRecords/` | Общая таблица связанных назначений и результатов, поиск, выбор строки, подгрузка и возврат фокуса |
| `admin/src/Questions/` | Карточка вопроса, шесть редакторов, смена типа и просмотр размещений |
| `admin/src/Questions/conditions.js`, `AnswerBlock/AnswerFields/`, `QuestionSettings/` | Операторы, редакторы условий и общие настройки вопроса |
| `admin/src/Tests/` | Карточка теста, настройки, разделы, структура, шкала, сводка и запись |
| `admin/src/Tests/TestCard/TestPanels/` | Общая форма всех вкладок, настройки прохождения, навигации, отображения и обратной связи |
| `admin/src/Tests/summary.js`, `numbers.js`, `sections.js` | Диапазоны баллов, точные пороги, интервалы и наследование навигации |
| `admin/src/Tests/TestCard/Publications/` | История, просмотр и восстановление версий |
| `admin/src/Tests/preview.js`, `testResponse.js` | Запросы, навигация, расчёт времени и проверка ответов API |
| `admin/src/Tests/TestCard/Preview/` | Инструкции, попытки, подсказки, три таймера, результат и разбор условий |
| `admin/src/TestAssignments/helpers.js`, `dates.js`, `validation.js` | Черновик назначения теста, доступные действия, локальное время, проверка полей и тела команд |
| `admin/src/TestAssignments/assignmentApi.js`, `assignmentResponse.js`, `useTestAssignment.js` | Запросы карточки, проверка подтверждения и редакции, повтор после обрыва |
| `admin/src/TestAssignments/AssignmentCard/` | Выбор сотрудника и публикации, сроки, показатели прохождения, история операций и подтверждения |
| `admin/src/TestAssignments/AssignmentFilters/` | Фильтры справочника, проверка UUID операции и перевод местного времени в UTC |
| `admin/src/TestAssignments/RelatedAssignments/` | Вкладки теста и сотрудника, список по операции внутри массовой выдачи, обновление при возврате из вложенной карточки |
| `admin/src/TestAssignments/AssignmentTest/` | Выбор опубликованного теста в индивидуальном и массовом назначении |
| `admin/src/TestAssignments/BulkAssignment/` | Параметры массовой выдачи, проверка расчёта, подтверждение, повтор запроса и открытие назначений по UUID операции |
| `admin/src/TestAssignments/RecipientPicker/`, `RecipientPreview/` | Множественный выбор по пяти справочникам, страницы расчёта одной редакции, счётчики, фильтры и исключения |
| `admin/src/TestResults/helpers.js`, `resultApi.js` | Чтение результатов через `parseTestJSON`, подготовка аннулирования, повтор POST с исходным ключом до подтверждения и только GET после него |
| `admin/src/TestResults/resultResponse.js`, `protocolResponse.js` | Проверка редакций, точных баллов, связей попыток, разделов, выданных вопросов и событий, в том числе неполных данных `legacy` |
| `admin/src/TestResults/useTestResult.js`, `useResultDetails.js` | Модель карточки результата, выбор засчитанной попытки, загрузка страниц по разделам карточки и отмена устаревших запросов |
| `admin/src/TestResults/ResultFilters/` | Фильтры по сотруднику, публикации, кадровому снимку, успешности, состоянию и периоду завершения |
| `admin/src/TestResults/RelatedResults/` | Вкладки теста и сотрудника с фиксированным UUID, отбором по состоянию, успешности и публикации теста |
| `admin/src/TestResults/ResultCard/`, `ResultCard/General/` | Карточка для чтения через RecordCard, сообщения и повтор запросов, исторические сведения, сроки и открытие связанных карточек |
| `admin/src/TestResults/ResultCard/Attempts/`, `Sections/` | Страницы по 50 попыток, показатели выбранного запуска, сохранённые результаты разделов и переход к протоколу с фильтром по разделу |
| `admin/src/TestResults/ResultCard/Protocol/`, `Protocol/Question/`, `Protocol/AnswerHistory/` | Выданные вопросы по разделам, разбор с форматированием из предпросмотра, история выбранного вопроса в порядке `sequence_number`. Отображается сохранённая оценка без повторной проверки на клиенте |
| `admin/src/TestResults/ResultCard/Actions/`, `Invalidation/`, `Invalidation/Recovery/` | Подтверждение с обязательной причиной, обработка конфликтов и повтор запроса. После подтверждения обновляются справочники результатов и назначений |
| `admin/src/TestResults/ResultCard/History/`, `admin/src/TestAssignments/AssignmentCard/AssignmentHistory/` | Общий журнал операций с точной принятой редакцией аннулирования. Сведения `legacy_invalidation` хранятся вне строк списка и не меняют смещение страниц |
| `admin/src/App/useCardSession.js` | Снимки черновиков вопросов, тестов, назначений и незавершённых аннулирований при истечении сессии |
| `admin/src/main.jsx` | Точка входа React, StrictMode, подключение CSS |
| `admin/src/**/*.module.css` | Стили и адаптивность компонентов админки |
| `admin/vite.config.js` | Vite с React-плагином и proxy /api/ в localhost:8083 |
| `admin/nginx/default.conf` | Раздача SPA и проксирование `/api/` в Go API |
| `admin/Dockerfile` | Сборка Vite в Node 22, раздача результата через Nginx |
| `api/main.go` | Пул PostgreSQL, HTTP-маршруты, запуск и остановка обработчика сроков назначений |
| `api/questions.go`, `api/question_usage.go` | Административный API банка вопросов и связанных тестов |
| `api/question_data.go`, `api/question_validation.go` | Типы и разбор JSONB, базовая и полная проверка вопросов |
| `api/question_conditions.go` | Операторы и точное сравнение текста и чисел для обеих версий |
| `api/tests.go`, `api/test_read.go` | Маршруты конструктора, списки и согласованное чтение карточки |
| `api/test_data.go`, `api/test_validation.go` | Контракт JSONB, проверка полей, состава и готовности |
| `api/test_threshold.go` | Минимум и максимум баллов допустимых вариантов раздела и теста |
| `api/test_write.go`, `api/test_structure.go` | Транзакции, повтор POST и синхронизация разделов и размещений |
| `api/test_snapshot.go`, `api/test_snapshot_read.go`, `api/test_snapshot_validation.go` | Формат снимка, блокировки, редакции и проверка готовности |
| `api/test_publish.go`, `api/test_versions.go`, `api/test_restore.go` | Выпуск, история, чтение и восстановление версий |
| `api/test_variant.go`, `api/test_grading.go` | Формирование варианта и проверка ответов |
| `api/test_attempt.go`, `api/test_attempt_time.go` | Состояние и команды попытки, навигация, таймеры, завершение и доступность повторного запуска |
| `api/test_attempt_data.go`, `api/test_attempt_variant.go` | Документы JSONB и восстановление состояния, порядка выдачи и первой выборки по снимку публикации |
| `api/test_attempt_store.go`, `api/test_attempt_command.go` | Транзакции активных прохождений, проверка владельца и редакции, повтор команд по `request_id` |
| `api/test_attempt_start.go`, `api/test_attempt_state.go` | Внутренние операции `start`, `next_attempt` и `state`, выборка по публикации, восстановление и выдача разрешённых результатов |
| `api/test_attempt_answer.go` | Внутренние команды `attempt` и `move`, запись текущей оценки, истории ответов и времени первой выдачи вопроса |
| `api/test_attempt_finish.go` | Завершение по команде `finish`, таймеру или сроку назначения, фиксация баллов и результатов разделов в одной транзакции |
| `api/test_attempt_assignment.go` | Зачёт попытки, интервал и окно повтора, окончательный результат по `finalize` или автоматически, срок действия от завершения засчитанной попытки |
| `api/test_attempt_timeout.go` | Фоновая обработка `due_at` и `next_timeout_at` в Go API, отдельная транзакция на назначение с `FOR UPDATE SKIP LOCKED` |
| `api/test_attempt_data_test.go`, `api/test_attempt_integration_test.go` | Проверка документов, чтение JSON и SQL из README, сценарии `TestPostgresSessions/Attempts` |
| `api/test_attempt_upgrade.go`, `api/test_attempt_upgrade_test.go` | Проверка активных попыток до фиксации 013, откат и продолжение прохождения после перехода с заполненной схемы 012 |
| `api/test_attempt_concurrency_test.go`, `api/test_attempt_timeout_test.go` | Конкуренция отдельных соединений, потеря подтверждения, откат и работа нескольких обработчиков |
| `api/test_assignment_data.go`, `api/test_assignment_validation.go` | Контракты управления назначениями, разбор запросов, проверка публикации, получателя и сроков |
| `api/test_assignment_data_test.go`, `api/test_assignment_validation_test.go` | Примеры запросов и ответов из README, фильтр HTTP, разрешённые поля, сроки и выбор публикации |
| `api/test_assignment_operation.go`, `api/test_assignment_store.go` | Отпечаток запроса, ключи получателей, транзакционная запись и повтор подтверждения из журнала операций |
| `api/test_assignment_operation_test.go` | Проверки нормализации, разделения авторов, повторов, конкурентной записи и отката в `TestPostgresSessions/TestAssignments` |
| `api/test_assignment_concurrency_test.go`, `api/test_assignment_rollback_test.go` | Конкуренция назначений с кадровыми правками, публикацией, прохождением и обработчиком сроков, откат и повтор после потери ответа в `TestAssignments/Concurrency`, `Locks` и `Rollback` |
| `api/test_assignments.go`, `api/test_assignment_create.go` | Административные маршруты назначения, проверка истории и запись индивидуального или повторного назначения |
| `api/test_assignment_options.go` | Выбор теста в Admin и Portal, пакетное чтение и кэш проверки неизменяемых публикаций |
| `api/test_assignment_create_test.go` | Проверки доступа и веб-запросов, конкуренции, старых назначений и сохранности результатов в `TestPostgresSessions/TestAssignments/Create` |
| `api/test_assignment_self.go`, `api/test_assignment_self_test.go` | Поиск и самостоятельное назначение в Portal, проверки сессии, публикаций и конкуренции с Admin в `TestPostgresSessions/TestAssignments/Self` |
| `api/test_assignment_recipients.go`, `api/test_assignment_recipients_test.go` | Внутренняя выборка по пяти кадровым критериям, решения по кандидатам и проверки `TestPostgresSessions/TestAssignments/Recipients` |
| `api/test_assignment_bulk.go` | Расчёт состава и редакции, блокировки кандидатов и пакетная запись назначений |
| `api/test_assignment_bulk_test.go`, `api/test_assignment_bulk_integration_test.go` | Проверки страниц, счётчиков, конфликтов, повтора и отката в `TestPostgresSessions/TestAssignments/Bulk` |
| `api/test_assignment_schedule.go`, `api/test_assignment_schedule_test.go` | Изменение доступности и продление, проверки таймеров в `TestAssignments/Schedule` и перенесённых попыток в `TestAssignments/Upgrade014/LegacySchedule` |
| `api/test_assignment_cancel.go`, `api/test_assignment_cancel_test.go` | Отмена назначения и активной попытки, проверка сохранности истории и результатов в `TestAssignments/Cancel` |
| `api/test_assignment_history.go`, `api/test_assignment_history_test.go` | Постраничное чтение журнала, проверка авторства, связей массовой выдачи и аннулирований до и после 015 в `TestAssignments/History` |
| `api/test_assignment_read.go`, `api/search.go` | Список и карточка назначения, фильтры, поиск, пакетное чтение настроек и расчёт доступности |
| `api/test_assignment_read_test.go`, `api/test_assignment_integration_test.go` | Границы времени, проверка выдачи и сверка с движком в `TestPostgresSessions/TestAssignments/Read` |
| `api/test_result.go`, `api/test_attempt_result.go` | Расчёт по порогам теста и разделов, выбор засчитываемой попытки |
| `api/test_results_data.go`, `api/test_results_validation.go` | Контракты результатов Admin, общие ошибки, проверка UUID, фильтров и страниц. Для аннулирования `resultInvalidateInput` разбирается через `readAssignmentRequest` |
| `api/test_results_data_test.go`, `api/test_results_validation_test.go` | Проверки состава JSON, точности чисел, пропущенных значений, ошибок чтения и параметров запросов. `TestResultREADME` сверяет примеры с публикацией, командами и HTTP-фильтром аннулирования |
| `api/test_results.go`, `api/test_results_read.go`, `api/search.go` | Справочник и карточка результатов Admin по кадровому снимку, публикации и засчитанной попытке. Для `server_time` и проверки `valid_until` используется `statement_timestamp()` |
| `api/test_results_read_test.go` | Доступ, поиск, фильтры, пагинация, границы срока действия и сохранность исторических показателей в `TestPostgresSessions/TestResults/Read` |
| `api/test_results_attempts.go` | История попыток в порядке запуска, признак зачёта и собственный `effective_due_at`. Итоги разделов связаны с публикацией по UUID. При общем тайм-ауте у неоткрытых разделов нет отметок времени |
| `api/test_results_attempts_test.go` | Группы `Attempts`, `Sections` и `Legacy` в `TestPostgresSessions/TestResults` проверяют зачёт, продление сроков, пороги, тайм-ауты и переход с 012. У завершённых до переноса попыток массив `sections` пуст |
| `api/test_results_protocol.go` | Для Admin и Portal `restoreIssuedVariant` проверяет состав всей выборки. Документы ответов и порядок вариантов читаются по страницам. Для показа используются сохранённые оценки и `reviewForPlayer` по закреплённой публикации |
| `api/test_results_protocol_test.go` | `TestPostgresSessions/TestResults/Protocol` сверяет протокол с выдачей Portal для снимков 1/1–3/3, проверяет выборку, очистки, таймеры и ошибки документов. Для `legacy` отсутствующий порядок вариантов не восстанавливается по публикации |
| `api/test_results_events.go` | История `submitted`, `cleared` и `legacy` по `assignment_answer_id`. В одном снимке PostgreSQL проверяются принадлежность размещения и исторические варианты, читаются число событий и запрошенная страница |
| `api/test_results_events_test.go` | `TestPostgresSessions/TestResults/Events` проверяет нумерацию, повтор команд, очистку, пропуски, разные выборки попыток, перенос с 012 и неизменность истории после чтения |
| `api/test_results_invalidate.go` | В `pgAssignmentStore.transact` после проверки повтора блокируется строка назначения. Время аннулирования задаёт PostgreSQL, редакция для журнала берётся из `UPDATE RETURNING` |
| `api/test_results_invalidate_test.go` | `TestPostgresSessions/TestResults/Invalidate` проверяет аннулирование действующих и просроченных результатов, конфликты ключей и редакций, сохранность попыток, ответов и команд |
| `api/test_portal_results.go`, `api/test_portal_results_data.go` | Три GET и отдельные структуры Portal. В одном снимке PostgreSQL сначала блокируется назначение владельца через `FOR SHARE`, затем `lockPortalSession` проверяет сессию. Настройки берутся из закреплённой публикации |
| `api/test_portal_results_test.go` | `TestPostgresSessions/TestResults/Portal` проверяет 64 сочетания флагов показа, доступ по сессии, зачёт, страницы, исторические попытки и аннулирование |
| `api/test_results_integration_test.go` | Регистрация подгрупп `TestPostgresSessions/TestResults` с отдельными БД и `postgresTestContext`. В `Security` проверяются права, отзыв одной сессии, чтение карточки и истории в Admin до и после фиксации, сохранность данных и представлений. `README` воспроизводит примеры результатов через HTTP и PostgreSQL, включая `Invalidate` и `Hidden` |
| `api/test_results_concurrency_test.go` | В `TestResults/Concurrency`, `Locks` и `Rollback` проверяются конкурирующие аннулирования, завершение, повторная выдача, чтение Portal, отзыв сессии, откат и потеря HTTP-подтверждения после `COMMIT` |
| `api/test_analytics_data.go`, `api/test_analytics_validation.go` | Контракты аналитики и проверка параметров через `readAnalyticsRequest`. Для пяти точных POST-путей в `auth.go` действует предел 64 КиБ |
| `api/test_analytics.go`, `api/test_analytics_query.go` | `registerTestAnalytics` использует административную сессию и `pgAssignmentStore`. В `analyticsReader.read` один снимок `REPEATABLE READ READ ONLY` и одно время PostgreSQL. Для результатов используй `resultSourceAt` с параметром времени. В отчёте результатов отбирай связанные попытки и вопросы через вложенные `EXISTS` |
| `api/test_analytics_assignments.go`, `api/test_assignment_read.go` | Для открытых назначений `assignmentAvailability` читает сокращённые настройки каждой публикации один раз через `assignmentProgressSQL`. Состояние определяет `fillProgress`. Если настройки не позволяют его подтвердить, отчёт возвращает `test_analytics_invalid_data`. Второй запрос считает группы и общий итог через `GROUPING SETS` |
| `api/test_analytics_assignments_test.go` | `TestPostgresSessions/TestAnalytics/Assignments` сверяет состояния с Admin, проверяет сроки до и после запуска, продление, повторную выдачу, исключения из долей, страницы и неизменность истории |
| `api/test_analytics_results.go` | `resultReportSQL` берёт показатели зачёта из `resultSourceAt` и считает итоги по исходным наблюдениям через `GROUPING SETS`. В секундах выдаются `total_duration` по зачёту, `attempts_duration` по всем завершённым попыткам, `calendar_duration` от первого запуска до окончательного завершения. Диагностика определяется по `is_passed IS NULL` |
| `api/test_analytics_results_test.go` | `TestPostgresSessions/TestAnalytics/Results` проверяет правила зачёта, «Меры длины», точность баллов и времени, гистограммы, границу `valid_until` и аннулирование без операции до 015 |
| `api/test_analytics_groups.go` | `groupReportSQL` считает уникальных сотрудников по исходным назначениям и результатам. `comparePublications` читает снимки страницы и предыдущих версий одним запросом. Границы баллов вычисляются через `pointRanges` |
| `api/test_analytics_options.go` | Варианты фильтров из `v_test_assignments` и `test_versions`. Поиск предшествует выбору последнего совпавшего названия. Редакции вопроса различаются по UUID и `revision` |
| `api/test_analytics_groups_test.go` | `TestPostgresSessions/TestAnalytics/Groups` и `Options` проверяют кадровые изменения, уникальные итоги, сравнение и восстановление публикаций, исторический поиск и страницы |
| `api/test_analytics_periods.go` | `calendar` строит границы в выбранной зоне. PostgreSQL распределяет события по этим моментам через `width_bucket`. Для накопленного числа участников учитывается первое появление сотрудника в выборке |
| `api/test_analytics_summary.go` | В том же снимке `summaryCharts` группирует выдачи по статусу и результаты по исходу, интервалам, публикациям, тестам и кадровым UUID. Категория без кадровой связи отделена от «Остальных». В ряду успешности по `attempt_number` после первых десяти номеров доля пересчитывается по оставшимся попыткам |
| `api/test_analytics_periods_test.go`, `api/test_analytics_summary_test.go` | `TestAnalyticsCalendar` проверяет встроенные зоны. В `TestPostgresSessions/TestAnalytics` группы `Periods` и `Summary` сверяют календарь с PostgreSQL, два основания периода, сравнения, гистограммы и итоги отчётов |
| `api/test_analytics_attempts.go` | `attemptSource` отбирает запуски и присоединяет итоговый зачёт через `resultSourceAt`. В `attemptComparisonsSQL` для группы и общего итога отдельно отбираются уникальные назначения. Формулы `attemptHistorySQL` используются и в кадровых группировках |
| `api/test_analytics_attempts_test.go` | `TestPostgresSessions/TestAnalytics/Attempts` сверяет отчёт с историей Admin и сводкой, проверяет продление, повторную выборку, предварительный и окончательный зачёт, отмену, аннулирование и распределения |
| `api/test_analytics_sections.go` | `checkSections` читает по одному снимку публикации на версию и проверяет каждую попытку через `resultAttempt.sections`. В том же снимке БД `sectionReport` связывает итоги, время и фактическую выдачу по UUID и считает группы и общий итог через `GROUPING SETS` |
| `api/test_analytics_sections_test.go` | `TestPostgresSessions/TestAnalytics/Sections` проверяет пороги и `require_all_sections`, тайм-аут, нулевую длительность, перестановку итогов, фильтры, аннулирование, повреждения и переход с 012. Для регрессии выполняй и `TestPostgresSessions/TestResults/Sections` |
| `api/test_analytics_questions.go` | `questionLabels` читает публикации одним запросом и сверяет уникальные размещения через `legacyProtocolItems` и `matchesQuestion`. В том же снимке БД `questionReport` считает показатели по колонкам выдачи. Для последней очистки используется общее с протоколом выражение `answerClearedSQL` |
| `api/test_analytics_questions_test.go` | `TestPostgresSessions/TestAnalytics/Questions` сверяет группы с `v_test_question_statistics`, проверяет смену выборки, таймеры, очистки, редакции, аннулирование и сочетание попыток, закрытых до и после миграции 013 |
| `api/test_analytics_integration_test.go`, `api/test_analytics_fixtures_test.go`, `api/test_analytics_query_test.go`, `api/test_analytics_security_test.go` | В `TestPostgresSessions/TestAnalytics` группы `Fixtures` и `Legacy` сверяют исходные данные, `Query` и `Security` проверяют снимок, фильтры, страницы, отмену, доступ и неизменность истории |
| `api/test_analytics_data_test.go`, `api/test_analytics_validation_test.go` | `go test -run '^TestAnalytics' .` из `api/` проверяет JSON, точность чисел, совместимость фильтров, показателей, сортировки и детализации |
| `api/test_player_data.go`, `api/test_preview.go`, `api/test_preview_session.go` | Выдача проигрывателю, API и реестр предпросмотров |
| `api/test_portal_player_data.go`, `api/test_portal_player_data_test.go` | Контракт Portal, строгий разбор семи команд, подтверждение и сводки без разбора ответов. Метод `assignmentCommand.validatedAnswer` общий с проверкой отпечатка |
| `api/test_portal_player_read.go`, `api/test_portal_player_read_test.go` | Личный список назначений и инструкция, проверка доступности и неизменности прохождения в `TestPostgresSessions/PortalPlayer/Read` |
| `api/test_portal_player.go`, `api/test_portal_player_test.go` | HTTP-команды прохождения, ограничения запросов, безопасная выдача и проверка отзыва сессии в `TestPostgresSessions/PortalPlayer/HTTP` |
| `api/test_portal_player_integration_test.go` | Команды, продолжение, шесть типов ответов, навигация, сроки, повторы, безопасность, перенос старой попытки и воспроизведение README через HTTP и PostgreSQL |
| `api/test_portal_player_concurrency_test.go` | Гонки вкладок, блокировки, отзыв сессии, откат и повтор команд в `PortalPlayer/Concurrency`, `Locks` и `Rollback` |
| `api/test_preview_assignment.go`, `api/test_preview_attempt.go` | Временное назначение, моделируемое время и хранение результатов предпросмотра |
| `api/go.mod`, `api/go.sum` | Go-модуль `corporate-lms/api`, зависимости pgx v5 |
| `api/Dockerfile` | Сборка Go в `golang:1.24-alpine`, запуск бинарника непривилегированным пользователем в Alpine |
| `postgres/schema.sql` | Полная актуальная схема для пустой БД; комментарии и примеры SQL-запросов |
| `postgres/migrations/` | Последовательные SQL-миграции `001`–`015` |
| `postgres/tests/testing_upgrade_013.sql`, `postgres/tests/testing_schema.sql` | Заполненная схема 012, контроль сохранности после перехода, ограничения и представления тестирования |
| `postgres/tests/testing_upgrade_014.sql`, `api/test_assignment_upgrade_test.go` | Переход с заполненной схемы 013, проверка отката и сохранности сроков, редакций и истории |
| `postgres/tests/testing_upgrade_015.sql`, `api/test_results_upgrade_test.go` | Переход с заполненной схемы 014, откат, повторная миграция и аннулирование перенесённого результата |
| `scripts/migrate.sh` | Применение ещё не выполненных миграций в Compose-сервисе `db` |
| `scripts/check-schema.sh` | Сравнение полной схемы и результата всех миграций |
| `scripts/check-question-coverage.sh` | Контроль покрытия банка вопросов для Go и JavaScript |
| `scripts/check-test-builder-coverage.sh` | Контроль покрытия конструктора отдельно для Go и JavaScript |
| `scripts/check-test-publication-coverage.sh` | Контроль покрытия публикаций и предпросмотра для Go и JavaScript |
| `scripts/check-test-attempt-coverage.sh` | Отдельная проверка покрытия Go для постоянных прохождений |
| `scripts/check-test-assignment-coverage.sh` | Отдельная проверка покрытия Go и JavaScript для управления назначениями тестов |
| `scripts/check-test-player-coverage.sh` | Отдельная проверка покрытия Go и JavaScript для проигрывателя Portal |
| `scripts/check-test-result-coverage.sh` | Отдельная проверка покрытия Go и JavaScript для результатов и протоколов Admin и Portal |
| `scripts/check-test-analytics-coverage.sh` | Из корня с `AUTH_TEST_DATABASE_URL` запусти `./scripts/check-test-analytics-coverage.sh` для проверки порога 80% операторов Go в производственных `api/test_analytics*.go` |
| `scripts/testing-coverage.sh`, `tests/coverage.sh` | Расчёт покрытия каждого из восьми модулей, тесты порога и состава отчётов |
| `tests/test-publication-fixtures.mjs` | Чтение примеров конструктора, публикаций, предпросмотра, назначений, проигрывателя и результатов прямо из README через `readmeExamples()` |
| `tests/test-assignments.test.mjs` | Контракты README в Admin и Portal, модель карточки, выбор получателей, обработка конфликтов и повторов |
| `tests/admin-card-helpers.mjs` | Общий стенд React для хуков назначений и результатов |
| `tests/test-results.test.mjs` | `node --test tests/test-results.test.mjs` сверяет примеры `json test-result`, проверяет в Admin смену выбора, точность, повторы и восстановление сессии. В Portal проверяются 64 сочетания настроек выдачи, точность баллов, поля разбора, `legacy`, отмена и повтор GET, аннулирование между запросами |
| `tests/test-player.test.mjs` | Контракт клиентского API, повторы команд, восстановление состояния, смена сотрудника, редакторы, навигация, подтверждения, таймеры с управляемыми часами, повторные попытки и итоговые сводки. Совместно с `createAuth` проверяется доступ к открытому результату после возврата на вкладку, смены сотрудника и выхода |
| `tests/admin-browser-server.mjs`, `tests/portal-browser-helpers.mjs` | Раздача Admin и Portal для Firefox, общий запуск браузера и примеры назначений для проверок авторизации и проигрывателя |
| `tests/test-player-browser.mjs` | Firefox с управляемыми ответами API и часами проверяет шесть редакторов, навигацию, таймеры, повторы, ошибки, смену сотрудника, фокус и касания |
| `tests/test-assignments-browser.mjs` | Firefox проверяет справочник, массовую выдачу, четыре уровня вложенности с черновиками, клавиатуру, касания и повторный вход |
| `tests/portal-dom-helpers.mjs` | Общее дерево элементов для проверок проигрывателя и результата Portal в Node.js |
| `tests/test-result-fixtures.mjs`, `tests/test-results-browser.mjs` | Общие данные проверок Node.js и Firefox. После сборки Admin команда `node tests/test-results-browser.mjs` проверяет карточку результата, связи, выбор попытки, пороги разделов, протокол шести типов вопросов, историю ответов, диагностику, данные `legacy`, аннулирование, конфликты, повтор запроса, восстановление сессии и фокуса. В Portal проверяются оба перехода к результату, история, фильтр разбора, сохранение страницы, возврат фокуса, клавиатура и касания |
| `tests/admin-e2e.mjs`, `tests/test-e2e-helpers.mjs` | Общий стенд Firefox, Nginx, Go API и PostgreSQL, запросы и сверка истории. Для Portal параметр `withPortal` подключает второй Nginx |
| `tests/test-assignments-e2e.mjs`, `api/test_assignment_e2e_test.go` | Выдача в Admin и Portal, сроки, отмена, повтор и сохранность результатов. Дочерний процесс Go запускает попытки в созданной стендом БД |
| `tests/test-player-e2e.mjs` | Сквозное прохождение через Portal, две вкладки, перезапуск API, потеря подтверждения, действия Admin и сверка журнала, ответов и зачёта через SQL |
| `tests/test-results-e2e.mjs` | На отдельном стенде PostgreSQL 17 команда `node tests/test-results-e2e.mjs` сверяет результаты Admin и Portal, разделы, выданные варианты и события с SQL. Проверяет пороги, таймеры, режимы разбора, сохранность истории после новой публикации, перевода и перезапуска API, аннулирование и повторное назначение |
| `README.md` | Запуск, API и проверяемые примеры, команды приёмки, переходы на 012–015 |
| `LICENSE`, `NOTICE` | Условия лицензии |

## Связь компонентов

- Портал: `http://localhost:8081`, Nginx монтирует `portal/` только для чтения.
  Nginx проксирует `/api/` в Go, настройки находятся в `nginx/portal.conf`.
- Админка: `http://localhost:8082`. Браузер запрашивает `/api/admin/health` на том же
  origin. Nginx удаляет префикс `/api/` и отправляет запрос в `http://api:8080/admin/health`.
  Для остальных путей работает SPA fallback на `index.html`.
- API: `http://localhost:8083`, внутри контейнера слушает `:8080`.
  Использует стандартный `net/http` и `pgxpool`, без отдельного фреймворка или ORM.
- БД: `postgres:17-alpine`, сервис `db`, база и пользователь `lms`.
  Compose публикует `5432:5432`. Данные хранятся в именованном томе `pgdata`.
  Compose-проект называется `corporate-lms`.
- API запускается после успешного healthcheck PostgreSQL. Проверяй готовность
  через TCP на `127.0.0.1` внутри `db`, поскольку временный сервер инициализации
  уже принимает подключения через Unix-сокет. Админка зависит от запуска API,
  но отдельной проверки его готовности в Compose нет.

API читает `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE`.
Compose передаёт их сам, пароль берёт из обязательной переменной `DB_PASSWORD`.

Маршруты в `api/main.go`:

- `GET /health`: Ping БД с таймаутом 3 секунды; при успехе JSON
  `{"status":"ok","database":"connected"}`, при ошибке HTTP 503 и
  `{"status":"error","database":"unavailable"}`.
- `GET /`: JSON `{"service":"corporate-lms-api","language":"go"}`.
  Шаблон `GET /{$}` в ServeMux соответствует только корню.

Healthcheck подтверждает соединение с БД, но не наличие прикладных таблиц.

## Модель данных

Ключи и ссылки — UUID с `gen_random_uuid()`. Имена, статусы, связи и важные даты
вынесены в колонки; дополнительные свойства большинства основных сущностей —
в `data jsonb`. `fullname` сотрудника вычисляется БД из частей ФИО.
Для основных карточек триггеры поддерживают `updated_at`.

Основные таблицы:

- `orgs` — организации; `subdivisions` — дерево подразделений каждой организации.
- `cost_centers` — дерево центров затрат.
- `collaborators` — сотрудники; `positions` — штатные единицы в подразделениях.
- `position_commons` — справочник типовых должностей.
- `boss_types` — типы руководителей; `func_managers` — руководители сотрудника,
  подразделения, организации или центра затрат. Заполнена ровно одна из четырёх
  ссылок на управляемый объект, руководитель задан через `person_id`.
- `collaborator_position_history` — история закреплений и основных должностей
  со снимками названий на момент события.
- `collaborator_states` — состояния сотрудника, например отпуск или больничный.
- `websoft_ids` — соответствие внешнего `websoft_id bigint` и UUID LMS с именем
  целевого каталога. При будущем импорте следует использовать это соответствие,
  как описано в комментариях схемы; готового импортера в репозитории нет.
- `v_collaborators` — представление сотрудника с основной должностью,
  подразделением и организацией.
- `test_assignments` связывает сотрудника с неизменяемой публикацией
  `test_versions`. Первый запуск фиксирует кадровый снимок из `v_collaborators`.
  Операции выдачи, изменения, отмены и аннулирования результата хранятся в `test_assignment_operations`.
  Попытки и команды прохождения описаны в [этапе 16](#этап-16-постоянные-прохождения).

Правила должностей находятся в SQL-функциях и триггерах, а не в Go:

- Сотрудник может занимать несколько должностей, должность занята максимум одним
  сотрудником либо вакантна. Основная хранится в `collaborators.main_position_id`;
  составной внешний ключ проверяет её принадлежность этому сотруднику.
  Поле `positions.is_main` существовало в старой схеме и удалено миграцией `003`.
- При закреплении единственной должности за сотрудником без основной она
  автоматически становится основной.
- Смена `positions.collaborator_id` записывает `assigned`/`unassigned`,
  смена основной должности — `main_set`/`main_unset`. При откреплении основной
  должности ссылка на неё очищается.
- `assignment_start_date`/`assignment_finish_date` описывают закрепление;
  `start_date`/`finish_date` — срок жизни штатной единицы. Даты закрепления занятой
  должности нельзя менять без смены сотрудника. Если дата события не задана,
  используется `current_date`.
- Физическое удаление должностей запрещено триггером: их закрывают статусом.
  Увольнение сотрудника или закрытие должности сами по себе не открепляют его.
- История упорядочивается по `event_seq`; `date` — кадровая дата,
  `created_at` — время записи. Внешний ключ истории на сотрудника не позволяет
  удалить сотрудника с историей; на исторические должности и подразделения
  внешних ключей нет.

## Запуск и миграции

Из корня, с установленными Docker и Docker Compose:

```bash
# Задать DB_PASSWORD и AUTH_ALLOWED_ORIGINS в окружении или локальном .env (не коммитить).
docker compose up -d --wait db
./scripts/migrate.sh
docker compose up -d --build --wait
curl http://localhost:8083/health
curl -fsS --retry 10 --retry-connrefused http://localhost:8081/api/health
```

Compose не подключает `schema.sql` к `docker-entrypoint-initdb.d` и не запускает
миграции автоматически. Для обычного развёртывания применяй миграции скриптом.
Полная схема — альтернативный способ создать таблицы в пустой БД и эталон для
сравнения, а не дополнительный шаг после миграций. Её применение само по себе
не заполняет журнал миграций.

`migrate.sh` создаёт `public.schema_migrations`, обходит SQL-файлы по имени,
пропускает записанные версии. Каждая миграция и запись её версии выполняются
в одной транзакции; advisory lock и повторная проверка версии защищают от
одновременного применения одной миграции. Ошибка останавливает скрипт.
Для 013 с активными назначениями скрипт собирает образ `api` и запускает
CLI `migrate-013` с SQL-файлом, смонтированным только для чтения. В той же
транзакции `lockedAssignment.load` проверяет каждое перенесённое прохождение.
Отложенный внешний ключ между временными таблицами `active_013` и `verified_013`
запрещает фиксацию без подтверждения всех UUID. Для пробного перехода на копии
используй [команду из README](README.md#переход-на-миграцию-013).

История миграций:

1. `001_create_collaborator.sql` — исходная оргструктура и сотрудники с bigint ID.
2. `002_convert_identifiers_to_uuid.sql` — переход на UUID и `websoft_ids`.
   Рассчитана только на пустые прикладные таблицы: проверяет отсутствие строк
   под блокировкой и прерывается при наличии данных. Не является переносом данных.
3. `003_collaborator_main_position.sql` — основная должность в карточке сотрудника,
   даты закрепления, история событий и соответствующие триггеры.
4. `004_create_auth.sql` — локальные учётные записи и серверные сессии.
5. `005_unique_collaborator_login_lower.sql` — уникальность кадрового логина
   без учёта регистра.
6. `006_card_authors.sql` — снимки логинов создателя и последнего редактора
   в `collaborators`, `orgs`, `subdivisions`, `positions`.
7. `007_position_common_authors.sql` — авторство карточек `position_commons`
   через тот же триггер. Справочник и связь со штатными должностями уже есть в 001.

8. `008_portal_access.sql` — перенос прежних employee в portal_credentials, разделение
   сессий и блокировок. Перед обновлением прочитать раздел README о миграции 008.
9. `009_subdivision_transfer_history.sql` — история переноса подразделений между организациями.
10. `010_create_testing.sql` — банк вопросов, конструктор и публикации.
11. `011_create_test_assignments.sql` — назначения, ответы, результаты и аналитика.
12. `012_extend_test_builder.sql` — `passing_points numeric(18,4)` у теста
    и раздела, `max_answer_attempts integer` у размещения, режим порога
    и проверка достижимости в `v_tests`. Существующие документы, редакции
    и публикации сохраняются. Таблицы назначений и ответов не меняются.
13. `013_create_test_attempts.sql` — попытки прохождения, выданные вопросы,
    история ответов и журнал команд. При неоднозначном восстановлении активных
    прохождений миграция останавливается и указывает UUID назначений.
14. `014_manage_test_assignments.sql` — журнал операций назначения, ссылки
    на операцию создания и предыдущее назначение. Переносит `effective_due_at`
    из назначения в каждую попытку без изменения её редакции и `updated_at`.
15. `015_test_result_invalidation.sql` — однократная операция `invalidate`.
    В одной транзакции сначала запиши аннулирование в завершённое назначение,
    затем подтверждение с тем же администратором, причиной и новой редакцией.
    Триггер берёт дату операции из `invalidated_at`. Старые аннулирования
    сохраняются без добавления записей в журнал.

При записи кадровых карточек и закреплении должностей `lockCardWrite` задаёт `lms.actor_login`
из серверной сессии только на время транзакции. Триггер `set_card_authors`
записывает `created_by` при создании и `updated_by` при каждой записи,
включая вложенные кадровые операции. Без автора значение NULL.
Общий блок `RecordCard/CardMetadata` показывает даты в часовом поясе
браузера и известные логины. Один щелчок по логину создателя или редактора
открывает вложенную карточку администратора. Административный
GET /admin/accounts/by-login?login=... ищет текущую учётную запись по логину
без учёта регистра. Связанный сотрудник открывается по ФИО, если он есть.
Для вложенных форм сотрудников используются уникальные formId.
Для переноса подразделений требуется миграция 009, для схемы тестирования — 010–015.

## Работа с изменениями и проверки

При изменении БД добавляй следующую миграцию и синхронно обновляй
`postgres/schema.sql`, чтобы оба способа создания схемы давали одинаковый результат.
Не заменяй уже применённые миграции правкой их содержимого: журнал хранит версии,
но не проверяет контрольные суммы.

Проверки выбирай по затронутой части:

```bash
# БД: изолированный Compose-сервис db на PostgreSQL 17 и тестовый DB_PASSWORD.
./scripts/check-schema.sh
./scripts/check-auth-schema.sh
./scripts/check-testing-schema.sh

# Backend, из api/:
go test -race ./...
go build ./...
go vet ./...

# Админка, из admin/, после установки зависимостей:
npm install --no-package-lock
npm run build
```

`check-schema.sh` создаёт и удаляет базы `lms_check_schema` и `lms_check_migr`
в контейнере `db`, сравнивает колонки, ограничения, индексы, триггеры, функции
и представления без учёта порядка колонок. Рабочую базу `lms` не меняет.
Не запускай параллельно несколько проверок: имена временных баз фиксированы.
Эта проверка сравнивает структуру, но не проверяет поведение кадровых операций.

В Go API есть unit-, HTTP- и интеграционные тесты авторизации, кадровых
операций, банка вопросов, конструктора, публикаций, предпросмотра,
постоянных прохождений, управления назначениями, проигрывателя Portal, результатов
и протоколов тестирования. CI-конфигурации пока нет.
В `admin/package.json` доступны `dev`, `build`, `preview`, но нет `test` и `lint`.
Зависимости админки: React 19, Vite 7, React-плагин Vite 5; lock-файла нет,
Dockerfile использует `npm install`. Go-модуль указывает `go 1.23.0` и
`toolchain go1.24.13`.

Для разработки UI можно запустить `npm run dev` из `admin/`, Vite проксирует `/api/` в `http://localhost:8083` с удалением префикса. Backend локально запускается из `api/`
командой `go run .` с доступной PostgreSQL и переменными `PG*`.

Секреты `.env`, ключи, зависимости, `dist`, дампы и данные БД исключены
через `.gitignore`. Не удаляй том `pgdata` при обычной пересборке.
Условия распространения: Apache 2.0 с Commons Clause; см. `LICENSE` и `NOTICE`.

## Авторизация после миграции 008

Администраторы используют accounts и auth_sessions, сотрудники — collaborators.login,
portal_credentials и portal_sessions. Вход, выход и проверка сессии под /auth для
Admin и /portal/auth для Portal. Разные cookie и лимитеры. cleanup-sessions чистит обе таблицы.
Портальные хеши никогда не включать в карточку, поиск или выдачу API.
Поведенческая проверка: `./scripts/check-auth-schema.sh` (отдельная временная БД, рабочую `lms` не изменяет).

## Go API: авторизация

`api/config.go`, `password.go`, `store.go`, `auth.go`, `limiter.go` содержат настройки,
Argon2id, PostgreSQL-сессии, HTTP и ограничения входа. Dockerfile собирает весь пакет.
Маршруты Go без префикса: POST /auth/login, GET /auth/me, POST /auth/logout,
GET /admin/health (RequireAuth + RequireRole admin). GET / теперь точный.
Настройки AUTH_* и тестовая AUTH_TEST_DATABASE_URL описаны в README.
AUTH_ALLOWED_ORIGINS обязательна; Compose передаёт настройки из окружения/.env.
Тесты: go test -race ./...; интеграционный TestPostgresSessions требует отдельного
доступного PostgreSQL с правом CREATE DATABASE и создаёт изолированную БД.

CLI в `api/cli.go`: `create-admin --login ...` (скрытый ввод с подтверждением,
только TTY, первый администратор под PostgreSQL advisory lock) и
`cleanup-sessions` (удаление expires_at <= now()). CLI использует только PG*,
AUTH_* проверяются только при запуске HTTP. Подробные Compose-команды — в README.
Интеграционный тест проверяет bootstrap двумя отдельными процессами и очистку.

## Компоненты Admin

Компоненты в `admin/src/` сгруппированы по экранам и назначению. Точки входа
компонентов находятся в `index.js`, состояние и запросы вынесены в хуки рядом
с представлениями. Каждый компонент импортирует свой CSS Module.
Оболочка App задаёт базовое оформление документа, а Button, Input и Select
владеют стилями соответствующих элементов управления.

Все новые карточки записей Admin оформляй по образцу сотрудника через
`admin/src/RecordCard/`. Общая оболочка задаёт заголовок, кнопки «Сохранить»
и «Сохранить и закрыть», крестик справа в заголовке, меню разделов слева и адаптивную рабочую область.
Сообщения карточки выводи через `RecordCard/CardMessage` справа от кнопки
«Сохранить и закрыть». На узком экране сообщения переходят под кнопки.
Используй `CardField` для текста и дат, `Fields.module.css` для групп полей,
`Relations.module.css` для связей только для чтения. Поле «Сотрудник» в общих сведениях
должности находится над полем «Типовая должность». Поиск включает уволенных сотрудников.

В карточках вопросов и тестов передавай в `RecordCard/useCardError` функцию
поиска поля по пути из API. Хук открывает вкладку по ближайшему `data-page`
и переводит фокус на поле. Для подтверждения операций внутри карточки используй
`RecordCard/ConfirmationDialog`. В `prompt.origin` передавай элемент для возврата
фокуса, в `prompt.answer` — обработчик согласия или отмены.

Для закрытия изменённых карточек через крестик или Esc используй общий
`RecordCard/SaveChangesDialog` с вопросом «Сохранить изменения?» и кнопками
«Да», «Нет», «Отмена». Передавай в `RecordCard` свойства `closePrompt`,
`dirty`, `formId` и `save`. Функция `save()` возвращает true только после
успешного сохранения. Флаг closePrompt.confirming управляет показом диалога.
Обычная кнопка «Сохранить» оставляет карточку открытой.
При уходе со страницы оставляй
браузерную защиту `beforeunload`.

## Авторизация интерфейсов

Admin использует `admin/src/auth.js`, Portal — идентичный `portal/auth.js`:
проверка сессии, вход, выход, таймаут и защита от запоздалых ответов.
Portal использует `app.js` и `style.css`; `nginx/portal.conf` подключён через Compose
вне публичной статики. Оба Nginx удаляют /api/; Vite делает то же самое.
Admin проверяет /api/admin/health. Сессия обновляется при focus/visibilitychange.
После ошибки выхода сохраняй `logoutPending` в `createAuth` и пропускай
проверки `me` до успешного выхода или нового входа. В обоих интерфейсах
«Повторить проверку» в этом состоянии повторяет `logout`.
Тесты: `node --test tests/auth.test.mjs`; браузерные проверки Firefox:
`node tests/auth-browser.mjs` после сборки Admin и установки Playwright Firefox.
Серверная приёмка и отложенные CLI-тесты выполняются отдельно после git pull.

## Этап 05: сотрудники

`api/employees.go` регистрирует административные маршруты сотрудников и доступа;
`admin/src/Employees/` — список, карточка, optimistic lock updated_at и доступ.
Карточка сотрудника содержит общие сведения, должности и историю. POST/PUT
принимают необязательный portal_password. Пустое значение сохраняет текущий пароль.
В интерфейсе поля пароля остаются только при создании. В сохранённой карточке
общий RecordCard/PasswordActions вызывает PUT /admin/collaborators/{id}/password
с password и updated_at. Ответ содержит updated_at и updated_by. Обе операции
смены пароля требуют логина и запрещены для сотрудника, связанного с текущим
администратором. Завершаются только сессии портала.
Поле «Администратор» показывает связанный логин только для чтения.
API карточки читает и сохраняет кадровый `login`, `sex` и `birth_date` из существующих колонок.
При создании сотрудника обязательны фамилия и логин. При редактировании логин можно оставить пустым.
Кадровый логин уникален без учёта регистра по индексу `collaborators_login_lower_idx`.
Миграция 005 сохраняет написание логинов и останавливается при существующих
дублях, различающихся только регистром.
Дубликат возвращает HTTP 409 и код `employee_login_taken`.
При PUT пропущенные `login`, `sex` и `birth_date` сохраняются, а пустая строка или null
очищают значение.
Общий adminLock=2026111301 используется также CLI.
Порядок административных блокировок: advisory → collaborators → accounts.
Создание сессии блокирует accounts и повторно сверяет активность и проверенный хеш.
Увольнение отзывает сессии портала и связанного администратора. При восстановлении
снимается только blocked_by_dismissal. Отвязка не активирует заблокированную запись.
Последний активный admin защищён; права admin проверяются на всех маршрутах.
Тесты: Go -race, TestPostgresSessions с AUTH_TEST_DATABASE_URL, Firefox
`node tests/employees-browser.mjs` после сборки Admin. Перед рабочей поставкой
обязательны backup и тест восстановления по README.

## Этап 06: оргструктура и должности

`api/structure.go` — организации, подразделения, должности, версии и проверки дерева;
`api/assignments.go` — закрепление, открепление, основная и чтение истории.
Все операции доступны только admin, изменения под adminLock 2026111301.
Кадровые транзакции блокируют сотрудников, затем должности; после триггеров
читают состояние повторно. Даты и события формирует существующая схема,
новой миграции нет. PostgreSQL — источник кадровых правил, React их не дублирует.
`admin/src/Structure/` — три колонки/мобильные экраны;
`admin/src/Assignments/` дополняет карточку сотрудника. На вкладке «Должности и история»
можно изменить основную должность. Кадровая история доступна только для чтения.
Закрытие должности сохраняет закрепление сотрудника. Физическое удаление недоступно.

POST и PUT должности принимают `collaborator_id`. Пропуск сохраняет закрепление,
null освобождает должность. Ответ включает `collaborator_fullname`. Новое закрепление
или замена возможны только при итоговом статусе active. Смена сотрудника сохраняется
одной транзакцией с должностью. PostgreSQL использует current_date. Маршруты assign
и unassign также используют текущую дату, передача произвольной даты отклоняется.

Организация должности определяется по подразделению. У новой должности доступны все
подразделения, у сохранённой — только подразделения текущей организации. API определяет
организацию по подразделению и отклоняет попытку её смены через PUT должности (409).
Для смены организации всей ветки используется отдельный перенос подразделения.
Организацию сохранённого подразделения можно менять только через меню «…» и отдельный
API переноса. При создании выбор родителя может автоматически заполнить организацию.
Параметр `exclude_id` исключает из списка организаций текущую организацию, а из списка
подразделений выбранный узел со всеми потомками.

В `api/transfers.go` маршруты относительно `/admin/subdivisions/{id}/` реализуют
расчёт `POST transfer-preview`, подтверждение `POST transfer` и чтение `GET transfer-history`.
Оба POST принимают `updated_at`, `org_id` и необязательный `parent_id`.
Перенос проверяет `revision` расчёта под adminLock. При конфликте `transfer_changed`
повторить расчёт и запросить новое подтверждение. Транзакция сохраняет в
`subdivision_transfer_history` прежнюю и новую организацию, родителей и автора
для каждого узла. Кадровые назначения не меняются. Требуется миграция 009.
Тесты этапа включены в TestPostgresSessions; Firefox: tests/structure-browser.mjs.
Локально проверены PostgreSQL 17, конкурентные назначения/циклы, снимки истории
и основная должность. Рабочая серверная приёмка требует backup и Docker/Firefox.

### Администраторы

В меню «Персонал» первыми идут «Сотрудники» и «Администраторы». Перед
«Должностями» оставлен отступ 8 px. Справочник «Администраторы» показывает все записи
`accounts`, включая заблокированные записи и администраторов
без сотрудника. Доступный только администраторам GET /admin/accounts принимает
q, limit, offset. Поиск по логину, ФИО, роли и статусу. Строка открывает
карточку администратора по логину. «Новая запись» создаёт администратора
через POST /admin/accounts (login, password, необязательные collaborator_id и is_active, по умолчанию true).
Для новой карточки available_for=new возвращает только свободных действующих
сотрудников. Первого администратора создаёт CLI. Связь меняется только из карточки администратора через
PUT /admin/accounts/{id} с updated_at, collaborator_id (UUID или null) и is_active.
PUT /admin/accounts/{id}/password принимает password и updated_at, возвращает
новый updated_at. Доступен через «…» только для другого администратора.
Смена собственного пароля запрещена (403). Смена пароля и отзыв auth_sessions
выполняются в одной транзакции, без изменения доступа к порталу.
Прежний маршрут PUT /admin/accounts/{id}/collaborator сохранён для совместимости.
При пропуске is_active обновление сохраняет текущий статус. Ручная блокировка
отзывает сессии администратора и запрещена для последнего активного администратора.
GET /admin/collaborators?available_for={id} возвращает действующих сотрудников,
свободных или привязанных к этому администратору. Общий RelationPicker используется
для выбора сотрудника и типовой должности.

### Типовые должности

В меню «Персонал» после «Должностей» расположен справочник «Типовые должности».
Административные маршруты `/admin/position_commons` (GET, POST) и
`/admin/position_commons/{id}` (GET, PUT) работают через общий API оргструктуры.
Поля карточки — код, обязательное название и статус (active, plan, archive).
В должности поле «Типовая должность» позволяет выбрать запись любого статуса,
открыть её двойным щелчком или очистить связь красным крестиком перед названием
либо через пункт «Очистить» контекстного меню. Пустое поле без текста и крестика.
В окне выбора показываются только записи справочника.
GET должностей возвращает `position_common_id` и `position_common_name`.
В PUT пропуск `position_common_id` сохраняет связь, null очищает её.
Название штатной должности независимо от названия типовой.

## Этап 07: оболочка Admin

`admin/src/AdminWorkspace/` — rail 72px, меню 240px, серверные таблицы,
индивидуальное состояние поиска и прокрутки и fullscreen dialog с dirty guard
и восстановлением фокуса. App отвечает за вход и подключает workspace.
Employees и Structure переиспользуются в embedded-режиме: initialId,
onDirty/onBusy/onSaved. EntityLookup — серверный поиск и выбор связей.
`admin/src/useInfiniteList.js` и `ListEnd.jsx` подгружают по 50 записей через
IntersectionObserver за 200 px до конца списка. API сохраняет limit/offset.
Это относится к основным таблицам, вариантам связей, кандидатам на должность
и кадровой истории. В AdminWorkspace `getSectionEntities()` задаёт состав меню
для `structure` и `tests`. Раздел помнит последний открытый справочник, каждый
справочник — поиск, выделение, прокрутку, версию списка и кэш по `slot`.
RecordDialog передаёт в `refreshLists` сущность сохранённой карточки на любом
уровне вложенности. Кадровые списки обновляются вместе, `questions` и `tests`
обновляются независимо друг от друга. Справочник `test-assignments` перечитывает
загруженные страницы после сохранения назначения, сотрудника, администратора
или теста. Сохранение `test-results` обновляет результаты и назначения на любом
уровне вложенности. Кадровые правки не меняют исторические сведения результата.
Для фильтров используй полные списки сотрудников и тестов, включая
уволенных сотрудников и закрытые тесты. При создании назначения набор доступных
записей ограничен. Фильтры применяются явно и сохраняются отдельно от поиска.
Прежняя вложенная трёхколоночная оргструктура больше не точка входа Admin.
Список structure.go дополнен q, статусом подразделений, организацией должностей,
проверкой пары org/subdivision и отображаемыми именами связей. Схема неизменна.
Поиск сбрасывает прокрутку. После сохранения загруженный диапазон обновляется, карточка остаётся открытой.
В «Результатах» нет действия создания. При исчезновении строки возвращай
фокус в поиск, в остальных справочниках — на «Новую запись».
Проверка в Firefox — `node tests/workspace-browser.mjs`.

Во вкладках «Назначения» и «Назначенные тесты» используй `useAssignmentLinks`
с фиксированным `test_id` или `collaborator_id`. Для новой карточки передавай
в `onOpenRelated` пятым аргументом контекст с `initialAssignment` и признаком
`bulk` для массовой выдачи. После записи обновляй список через обратный вызов
при закрытии. У черновиков родителей сохраняй исходные `revision` и `updated_at`.

Для вкладок результатов передавай в `useResultLinks` тот же фиксированный
`test_id` или `collaborator_id`. При возврате после записи `useRelatedTable`
перечитывает загруженные страницы с прежними фильтрами через `useInfiniteList`.
Если через вложенные карточки повторно открыли и аннулировали тот же результат,
`RecordDialog` сообщает об этом исходной карточке при возврате. Она обновляет
данные через GET без повторного уведомления о записи.

В карточке сотрудника и ответах кадровых назначений `has_multiple_positions` показывает,
закреплены ли за сотрудником две или более должности. В этом случае стрелка
в поле «Основная должность» открывает раздел «Должности и история».
В общих сведениях сотрудника двойной щелчок, Enter или касание значения
открывают связанную карточку поверх текущей через `RecordDialog`.
Из сохранённого подразделения так же открывается организация, из должности —
подразделение. Для вложенных карточек оргструктуры используем
уникальный `formId` на каждый экземпляр. После сохранения на любом уровне
обновляем названия связей при возврате через все предыдущие карточки.
Поля `position_id`, `subdivision_id`, `org_id` и их названия поступают из
`v_collaborators` в ответах сотрудников и кадровых операций.
После сохранения связанной записи при возврате обновляются связи.
Если у сотрудника есть черновик, сохраняются его данные и версия `updated_at`.

## Этап 08: поиск по всей карточке

`api/search.go` строит разрешённые JSON-документы текущих карточек и SQL EXISTS
по скалярным значениям (без ключей, паролей и сессий). Связи не размножают строки.
Дополнительные данные включены, даты ищутся ISO/ДД.ММ.ГГГГ, статусы — также по-русски.
В AdminWorkspace поиск отправляется после паузы 300 мс. В «Назначениях» и «Результатах»
панель фильтров работает отдельно от поиска. Кадровое меню статично,
иконки без подписей. Row dblclick/Enter открывает dialog,
touch-команда доступна после выбора. Hover/active/focus различаются, reduced-motion
отключает переходы. PostgreSQL-проверки: testFullCardSearch в TestPostgresSessions.

## Общий Orchestrator

Используй команду `team` из отдельного репозитория Orchestrator. Профиль LMS и его
тесты находятся в `.orchestrator/`. Настройки — `team config` (общий `../Orchestrator/config.toml` и локальный `.orchestrator/project.toml`).
Диагностика — `team doctor`, тесты — `team test`.
Запуски хранятся в `target/llms-team/` и игнорируются Git. Во время develop
не редактируй проект параллельно и не запускай вложенную команду агентов.
Подготовка проверок и условия доступа к тестовым БД описаны в [README](README.md#проверки-lms).

Для автоматического стенда PostgreSQL 17 профиль LLMS использует локальный маркер
`target/llms-team/podman`, rootless Podman и Docker Compose. Маркер игнорируется Git.
При наличии AUTH_TEST_DATABASE_URL или LLMS_TEAM_DB применяется ручной режим.
Профиль запускает team.test из корня Git, проверки приложения — во временной копии.

## Этапы 09–10. Хранение тестирований

В миграциях 010–011 реализованы семь таблиц и пять представлений.
Миграция 013 добавляет три таблицы и представление `v_test_assignment_attempts`.
Миграция 014 добавляет журнал выдачи и изменения назначений. Правила
записи приведены в [этапе 17](#этап-17-управление-назначениями-тестов).
Миграция 015 добавляет в этот журнал аннулирование результата без изменения
истории прежних назначений.

Административные API вопросов, конструктора и публикаций описаны в этапах 11–15.
См. [контракт хранения и примеры запросов](README.md#тестирование).

- Банк `questions` связан с `tests` через `test_questions` и `test_sections`.
  Редакцию увеличивает БД. Изменение каждой дочерней строки обновляет родителя.
  В начале сохранения блокируй тест с проверкой ожидаемой редакции, в конце
  перечитывай итоговую редакцию. Задавай `lms.actor_login` в транзакции.
- Для публикации блокируй тест, разделы, размещения, затем вопросы в порядке UUID.
  Выбирай режим чтения размещений, совместимый с `FOR SHARE` при смене статуса
  вопроса. `v_tests.can_publish` даёт только предварительную оценку. Перед
  публикацией выполни `validateActiveQuestion` для каждого вопроса под блокировкой.
  В `test_versions.data` хранятся эталоны, документ целиком сотруднику не выдавай.
  Существующие публикации неизменяемы, назначения привязаны к выбранной версии.
- Для `test_assignments` и дочерних таблиц соблюдай
  [порядок блокировок и записи этапа 16](#этап-16-постоянные-прохождения).
- `postgres/tests/testing_schema.sql` выполняется через `./scripts/check-testing-schema.sh`
  в отдельной временной базе Compose. В профиле проверка называется `db.testing`.
  Скрипт также проверяет переходы 011 → 012 → 013 → 014 → 015. Откат и повторный
  переход с фиксацией проверяют `TestPostgresSessions/TestAssignments/Upgrade014`
  и `TestPostgresSessions/TestResults/Upgrade015`.

После миграции 012 `tests` и `test_sections` допускают одно из значений
`passing_percent` и `passing_points` или два NULL. В версии 1 общий процент
обязателен для публикации, у раздела он необязателен. В версии 2 режим задан
в `data.passing_mode` (`none`, `percent`, `points`). В `v_tests.can_publish`
абсолютные пороги сравниваются с минимальной суммой допустимой выборки.
В `test_questions.max_answer_attempts` NULL означает наследование из банка.

## Этап 11. Банк вопросов в Admin и Go API

[Маршруты и примеры запросов](README.md#банк-вопросов) и
[матрица смены типа](README.md#смена-типа-вопроса) описывают контракт.
`admin/src/Questions/QuestionCard.jsx` использует `RecordCard` с `sharedForm`
для разделов «Общие сведения» и «Дополнительно». `QuestionUsage` читает
размещения сохранённого вопроса. `useQuestionUsage` обновляет список по
`revision` и после сохранения вложенного теста даже при прежней редакции вопроса.
В `useQuestion` сохранённая карточка и правки разделены. `questionSave.js`
выполняет запросы через `structureApi` и обрабатывает конфликты HTTP 409.

Для восстановления вопроса после истечения сессии используй общий
[механизм черновиков](#черновики-вопросов-тестов-и-назначений).

`registerQuestions` в `api/questions.go` защищает пять маршрутов через
`RequireAuth` и `RequireRole("admin")`. `GET /admin/questions` возвращает
список, `POST /admin/questions` создаёт вопрос. Для чтения карточки служит
`GET /admin/questions/{id}`, для обновления — `PUT /admin/questions/{id}`.
После POST (201) и PUT (200) клиент получает полную актуальную карточку.
Список содержит только `id`, `title`, `type` и `status`.
Поиск использует разрешённые поля `questionSearchDocument` из `api/search.go`.
При создании и обновлении `lms.actor_login` задаётся в транзакции без кадрового `adminLock`.
Лимит тела запроса для записи вопросов и тестов, публикации и предпросмотра —
1 МиБ. Такой же лимит в `authService.csrf` установлен для точных путей
`POST /admin/test-assignments/bulk-preview`, `POST /admin/test-assignments/bulk`
и `POST /portal/test-assignments/{id}/play` с полным UUID назначения.
Для остальных изменений, включая восстановление, лимит составляет 8192 байта.

При повторе POST после обрыва сохраняй `createKey` из `newQuestion()` в
заголовке `Idempotency-Key`. API вычисляет UUIDv8 вопроса из UUID аккаунта
и ключа. Одинаковая запись первой редакции возвращается без UPDATE.
Без заголовка PostgreSQL генерирует случайный UUID. При расхождении полей
или смене редакции HTTP 409 `question_creation_conflict` содержит `id`.
Прочитай карточку по этому UUID и сохрани локальные правки для следующего
PUT. Если редакция уже изменилась, предложи явную перезагрузку.

PUT принимает все редактируемые поля и ожидаемую `revision`. После блокировки
вопроса `FOR UPDATE` сервер проверяет редакцию, сохранённый документ и входные данные.
При переходе из `active` в `draft` или `archive` он блокирует размещения `FOR SHARE`
в порядке `test_id`. При ненулевом количестве требуется `confirmation.tests_count`.
При его отсутствии или расхождении сервер завершает транзакцию и возвращает
HTTP 409 `question_status_confirmation_required` с актуальным `tests_count`.
Повтори PUT только после нового подтверждения. При нуле размещений оно
не нужно. Отмена возвращает только сохранённый статус, остальные правки остаются.
При устаревшей редакции сервер возвращает HTTP 409 `question_revision_conflict`.
В этом случае сохраняй локальные данные и редакцию
до успешной явной перезагрузки через GET. Проверь ответ через
`checkQuestionResponse` до замены черновика. После загрузки новой редакции
обнови список вопросов, оставь карточку открытой и верни `false` из `save()`.
Правка вопроса не меняет размещения,
публикации, назначения и результаты.
`GET /admin/questions/{id}/tests` в `api/question_usage.go` показывает связанные
тесты всех статусов, фактические баллы и их источник (`question` или `test`).

Для GET карточки и проверки сохранённого документа под блокировкой PUT
используй `readStoredQuestionData(kind, status, raw)` из `api/question_validation.go`.
Он вызывает `parseQuestionData(kind, raw)` и дополнительно проверяет ответы
активного вопроса версии 2. При записи вызывай `validateQuestion`, который
передаёт в разбор статус. Это важно для обязательного `tolerance` при активации.
Для `draft` и `archive` достаточно базовой проверки. При ошибке разбора
нельзя подменять документ пустым или перезаписывать его. UUID вариантов,
пар и сторон уникальны в пределах вопроса. Числа `value`, `upper_bound` и
`tolerance` хранятся в Go в миллионных долях. В JSON передавай числа или `null`.
В Admin `parseAnswerNumber` из `admin/src/Questions/answers.js` проверяет строку
до преобразования в Number и сверяет значение после сериализации.

В Admin `getQuestionDraft` дополняет версию 1 начальными настройками и
операторами `eq` для текста и `tolerance` для чисел. В `conditions.js` находятся
названия операторов и правила смены условия. `getQuestionBody` выбирает версию 2
при использовании новых возможностей или если версия 2 уже сохранена.
`getQuestionState` восстанавливает незавершённый ввод без преобразования чисел.

`answers.js` сохраняет UUID при правке, смене оператора и перестановке.
`conversion.js` рассчитывает потери до смены типа. Подтверждение нужно только
при потере данных. Сохраняй исходный текст. Для выбора, ранжирования и левых
элементов `match_item` проверяй дубликаты через `visualQuestionText`.
Для сравнения без учёта регистра используется `cases.Fold()` из `golang.org/x/text`.
Правые значения могут повторяться. Для `gap_fill` учитывай флаги `grading` и
оператор, для чисел сравнивай оператор и все его применимые операнды.

## Этап 12. Конструктор тестов в Admin и Go API

[Контракт и примеры JSON](README.md#конструктор-тестов) описывают пять
маршрутов `registerTests`. Все требуют `RequireAuth` и `RequireRole("admin")`.
Пути Go указаны без префикса `/api`.

- `GET /admin/tests` читает `v_tests`, `GET /admin/tests/question-options`
  выбирает только активные вопросы. Оба принимают `q`, `limit`, `offset`
  и возвращают `items` и `total`. Поиск ограничен `testSearchDocument`
  и `questionOptionSearchDocument` из `api/search.go`. Список тестов возвращает
  `passing_mode`, `passing_percent` и `passing_points`. Поиск различает
  «Без общего порога» и «Не задан», принимает точку и запятую в дробях.
- `GET /admin/tests/{id}` читает карточку с разделами и размещениями по
  `sort_order` в одном снимке `REPEATABLE READ`. Не выдавай `test_versions.data`,
  эталоны и правила проверки вопросов через конструктор. В карточке и
  `question-options` поле `default_max_answer_attempts` показывает лимит банка.
  Для вопроса версии 1 он равен единице. При неизвестной версии вопроса
  или повреждённом лимите поле отсутствует. В Admin показывай «Лимит банка
  неизвестен». При записи размещения передавай
  в `max_answer_attempts` индивидуальный лимит или `null` для наследования.
- `POST /admin/tests` возвращает 201, `PUT /admin/tests/{id}` — 200.
  Оба возвращают полную карточку. Для простого POST достаточно названия.
  Начальные значения — `draft`, `assigned` и раздел «Основной». Автоматический
  раздел получает версию теста, в версии 2 его `passing_mode` равен `none`.
  В PUT передавай все редактируемые поля с ожидаемой `revision`, без вычисляемых
  сведений. Понижение версии теста или сохранённого раздела с тем же UUID запрещено.

Для теста и раздела `parseTestData` и `parseTestSectionData` принимают JSONB
версий 1 и 2. В версии 1 достаточно `schema_version`. В версии 2 обязателен
`passing_mode`, пропущенные настройки `attempts` получают начальные значения.
В `navigation.show_question_map` значение `null` у теста означает автоматический
выбор, у раздела — наследование. Раздел версии 2 или заданный лимит
`max_answer_attempts` требуют теста версии 2. Для `test_questions.data`
используй `parseTestQuestionData` только с версией 1. Сохраняй дополнительные
параметры размещения как `json.RawMessage`. Не перезаписывай повреждённые
документы или неизвестную версию. `validateTestInput` проверяет обязательные
условия записи. `publicationWarnings` и `v_tests.can_publish` отражают готовность
отдельно от `status` и последней публикации. Незавершённый `active` можно сохранить.
Изменение конструктора не затрагивает публикации, назначения, ответы и результаты.

`pointRanges` считает баллы в десятитысячных долях. Обязательные вопросы входят
в размер выборки. Для остальных мест берутся самые дешёвые вопросы для минимума
и самые дорогие для максимума. `readinessWarnings` сравнивает абсолютный порог
с минимумом отдельно для теста и каждого раздела независимо от `require_all_sections`.
При выпуске и предпросмотре `validateSnapshotReadiness` берёт стоимость вопросов
из заблокированных редакций, при чтении публикации — из сохранённого снимка.
Индивидуальные `points` размещения имеют приоритет над `default_points` вопроса.

### Порядок записи теста

1. В `pgTestStore.write` установи локальный `lms.actor_login` без кадрового
   `adminLock`. В PUT сначала `tests FOR UPDATE` и проверка `revision`,
   затем чтение всех сохранённых документов, проверка входа и `diffTestStructure`.
   В `readTestDocuments` для GET и PUT проверяй согласованность сохранённых
   порогов, версий и лимитов через `validateParsedTestInput`. Старую карточку
   без разделов можно открыть, для PUT требуется хотя бы один раздел.
2. Перед изменением размещений заблокируй все вопросы старого и нового состава
   через `FOR SHARE` в порядке UUID. Для добавлений и замен проверь активность
   под блокировкой. Для новых UUID элементов возьми advisory locks `test_elements`
   по порядку ключей и проверь занятость в обеих дочерних таблицах.
3. Сначала запиши изменённые поля родителя. Отложи только уникальность
   `sort_order`. Создай и обнови разделы. Удали исчезнувшие и заменяемые
   размещения до любых вставок размещений, поскольку `UNIQUE(test_id, question_id)`
   действует сразу. Перемести и обнови оставшиеся строки, вставь новые и
   заменённые с переданными UUID. Это сохраняет UUID при обменах и циклах.
   Удали ненужные разделы последними. Верни ограничения в `IMMEDIATE`.
4. Перечитай полную карточку внутри транзакции. Триггеры меняют редакцию для
   каждой записи дочерней строки. Идентичный PUT оставляет редакцию прежней.
   При любой ошибке откати всю транзакцию.

Для повтора POST передавай исходный `createKey` в `Idempotency-Key`.
`creationID("tests", actor.ID, key)` задаёт UUID теста, для автоматического
раздела используется `creationID("test_sections", id, "main")`. При повторе
проверь под блокировкой `created_at = updated_at` и
`revision = 1 + sections_count + questions_count`. Сравни поля теста через
`sameTestFields`, а разделы из `testCreationFields` без сведений банка как JSONB.
При совпадении верни 201 без записи. При 409 `test_creation_conflict` используй
возвращённый `id` для GET и сохрани правки для следующего PUT, если редакция исходная.
При более поздней записи или 409 `test_revision_conflict` замени черновик
только после явного согласия и успешного GET с `checkTestResponse`.

### Карточка теста

`admin/src/Tests/TestCard/` использует `RecordCard` с `sharedForm` и уникальным
`formId`. Для теста с вопросами передавай `saveUnchanged`, чтобы «Сохранить
и закрыть» проверяло редакции вопросов даже без правок. Все вкладки сохраняются
вместе. В `useTest` разделяй сохранённую карточку, черновик и сведения вопросов.
`helpers.js` формирует тело запроса,
`numbers.js` переводит минуты в целые секунды без округления. `testSave.js`
выполняет запросы через `structureApi`. Пятый аргумент принимает объект с
`headers` и `parse`. Для чтения карточки, ответа записи и копирования данных
размещения используй `parseTestJSON` из `numbers.js`, чтобы сохранить точные
числа в дополнительных параметрах и абсолютных порогах. Проверяй ответ записи
через `checkTestWrite`. При повторном чтении передавай в `readTest` сохранённую
карточку третьим аргументом для проверки версий теста и разделов по UUID.

В Admin `newTest()` создаёт тест версии 2 с незаполненным процентным порогом,
у раздела исходный режим — `none`. Для старых карточек `getTestDraft` добавляет
начальные настройки в форму. `getTestBody` сохраняет версию 1 до использования
расширенных настроек. В черновике храни числовой ввод строками. Необязательное
поле `attempts.interval_unit` задаёт единицы ввода интервала, по умолчанию
секунды. В API передавай только целое число секунд в `interval_seconds`.
При восстановлении через `restoreTestState` сохраняй незавершённый ввод.

В `TestCard/TestPanels` поля всех вкладок остаются в общей форме.
`AttemptSettings` объединяет попытки прохождения, длительность, сроки и политику
времени. `DisplaySettings` управляет видимостью элементов во время прохождения,
`FeedbackSettings` — выдачей результатов и сообщением после завершения.
При отключении повторного прохождения или показа результата сохраняй значения
зависимых полей. В `TestCard/helpers.js` согласуй `getTestPageByField` с
`data-page` вкладок. Если поле ошибки отключено, `findTestField` возвращает
управляющее поле.

`PassingThreshold` задаёт проходной балл теста на вкладке «Шкалы» и порог
каждого раздела в его настройках. Меняй режим явно. Очистка числового поля
сохраняет выбранный режим и оставляет порог незаполненным. Для отключения
порога выбери `none`. В `useTest` одна сводка `getTestSummary` используется
редакторами порогов, таблицей разделов и структурой. В `PlacementAttempts`
лимит ответа относится к размещению и сохраняется при замене вопроса.

В `sections.js` сохраняй различия `null`, `true` и `false` для навигации.
Общий `TestCard/QuestionMap` в `NavigationSettings` предлагает автоматический
показ карты, в `SectionSettings/Navigation` — наследование. При автоматическом
выборе `getEffectiveNavigation` учитывает фактический режим переходов раздела.
Обязательные вопросы уже входят в размер случайной выборки. В `structure.js`
значения `points: null` и `max_answer_attempts: null` означают наследование
`default_points` и `default_max_answer_attempts` из банка. При возврате
из вложенной карточки обновляй сведения банка без изменения черновика и
исходной `revision` теста. Для новых размещений используй GET вопроса.
При обмене учитывай вопрос в сохранённом составе независимо от его прежнего
размещения. Объединяй сведения банка и выбранные вопросы с текущим состоянием
по UUID и редакции. Если пришли устаревшие редакции вопросов, сохрани прежние
показатели готовности. При записи сравнивай `question_revision`, сообщай
об изменениях до закрытия.
`summary.js` считает локальную сводку отдельно от сохранённых показателей.
Сравнивай абсолютный порог с минимумом допустимой выборки в десятитысячных
долях через `BigInt`. Проверяй разделы независимо от `require_all_sections`.
Шкала независима от проходных баллов. Соблюдай
[правила сравнения до округления](README.md#процентная-шкала-и-проходные-баллы).

### Черновики вопросов, тестов и назначений

`useCardSession` в App хранит снимки изменённых форм в памяти вкладки.
`useCardSnapshot` снимает только собственную запись при закрытии вложенной
карточки. При истечении сессии восстанавливай последний активный черновик
только для того же UUID администратора и той же сущности. Сохраняй `saved`,
`draft`, `page`, сведения `questions` у теста и исходную `revision` или `createKey`.
Открывай восстановленную карточку с `initialId = null` без повторного GET
и автоматической записи. При явном выходе, смене пользователя, отказе от
правок или успешной записи снимок удаляется. Сохраняй защиту `beforeunload`.

Для `test-assignments` хук `useTestAssignment` сохраняет также `conflict`
и ожидающую операцию `pending` с исходным ключом и телом запроса. У продления
и отмены может не быть правок полей. После входа вызови `retry()` только
по действию пользователя. Если подтверждение уже получено, повторяется
только GET. При конфликте редакции сохраняй черновик до явного `reload()`.
Храни `command` до получения определённого ответа, чтобы при отказе после
повтора восстановить параметры команды. После записи во вложенной карточке
перечитывай назначение через `refreshRelated`. Сохраняй исходную `revision`
изменённой формы и сообщай о конфликте.

В `useBulkAssignment` после истечения сессии восстанавливай в той же вкладке
для прежнего администратора `draft` и `pending`. Предварительный расчёт
не восстанавливай. Если запрос ожидает подтверждения, по кнопке «Повторить
запрос» отправляй сохранённое тело с исходным ключом. До отправки массовой
выдачи требуй нового расчёта после повторного входа.

## Этап 13. Публикации и предпросмотр тестов

[Пять маршрутов и примеры JSON](README.md#маршруты-публикаций-и-предпросмотра)
зарегистрированы в `api/main.go`. Все требуют `RequireAuth` и `RequireRole("admin")`.
В Go пути начинаются с `/admin/tests/{id}`, в браузере добавь `/api`.

- `registerTestPublish` обслуживает `POST /publish`. Передай `revision`,
  `question_revisions` для всего состава и `expected_published_version`
  (`null` до первого выпуска).
- `registerTestVersions` обслуживает `GET /versions` с `limit` и `offset`,
  `GET /versions/{version}` и `POST /versions/{version}/restore`. В теле
  восстановления передай только номер `expected_published_version`.
  Страница содержит показатели `v_tests`. `testVersionInfo.details` берёт
  из снимка исторические настройки и формулировки без эталонов.
- `registerTestPreview` обслуживает `POST /preview`. В `start` передай
  редакции теста и вопросов. Для `state` нужен `preview_id`, для `attempt`,
  `move`, `finish`, `advance_wait`, `next_attempt`, `finalize` и `close`
  ещё и `state_version`. См. [пробное прохождение](README.md#пробное-прохождение).

Для выпуска и восстановления нужен `Idempotency-Key`. `withLockedTest` задаёт
локальный `lms.actor_login` и берёт `tests FOR UPDATE`. Проверь повтор по
`creationID("test_versions", actor.ID, key)` до проверки последней версии.
Совпадение возвращает прежние метаданные с HTTP 201. При несовпадении операции
верни 409 `test_publication_conflict`, при устаревшем номере новой операции —
409 `test_published_version_conflict`. Под блокировкой выдели следующий номер.
Восстановление сверяет исходную строку через `readSnapshot` и копирует её
`data` и `source_revision`, записывая `restored_from_version_id`. Текущий банк,
конструктор, назначения и результаты сохраняются.

`previewSnapshot` берёт `tests FOR SHARE`. При запуске и выпуске
`lockedTest.snapshot` сверяет `revision`, блокирует разделы, размещения и
вопросы через `FOR SHARE` по UUID внутри каждой группы. `checkSnapshotRevisions`
возвращает `test_question_revision_conflict` с `changed_questions` при отличии
состава или редакций. `validateSnapshotSource` проверяет полный состав, включая
`validateActiveQuestion` для исходного JSONB каждого вопроса. Проверка обязательна
при любом статусе теста. `parseTestSnapshot` сверяет `schema_version` и
`grading_engine_version` с версией конструктора и полным составом до выборки.
Для конструктора версии 1 используй [формат снимка](README.md#снимок-и-порядок-блокировок)
1/1 с вопросами только версии 1 или 2/2 при наличии вопроса версии 2.
Конструктор версии 2 всегда даёт снимок 3/3. Сохраняй исходные версии
разделов и вопросов, документ размещения остаётся в версии 1.

В 3/3 записывай `passing_points` теста и каждого раздела, `max_answer_attempts`
и `effective_max_answer_attempts` каждого размещения. При чтении сверь
фактический лимит с переопределением или историческим вопросом. В настройках
версии 2 обязательны `navigation.show_question_map` и все поля `attempts` теста.
Сохраняй явный `null` для отсутствующего порога, автовыбора и наследования.
В GET версии для 2/2 и 3/3 выдавай лимит банка `default_max_answer_attempts`
и фактический лимит из снимка. Для 1/1 действует одна попытка ответа.
Полный документ и параметры размещения остаются на сервере.
Для публикации и предпросмотра действует общий предел снимка в 8 МиБ.
`lockSnapshotQuestions` проверяет суммарный размер вопросов при чтении,
`marshalWithLimit` проверяет полный JSON перед записью или формированием варианта.

`buildTestVariant` формирует первый вариант после транзакции. Для повторной
выдачи сохрани `variantSelection` и вызови у него `buildVariant`. При
`reselect_questions: false` в `fixedItems` хранятся ссылки на размещения
в порядке разделов исходного снимка до перемешивания. При `true` каждый
вариант выбирается из полного снимка. Порядок вопросов и ответов в обоих
случаях формируется заново с учётом настроек.

`variantNavigation` применяет настройки раздела поверх настроек теста.
В автоматическом режиме карта видна только при итоговом `mode: free`.
Видимость карты не влияет на разрешения переходов. Для снимка 3/3
`stateForPlayer` выдаёт вычисленный `navigation.show_question_map`,
для 1/1 и 2/2 его по-прежнему определяет клиент по режиму навигации.
`variantItem.maxAttempts` использует `effective_max_answer_attempts` снимка 3/3
или исторический лимит вопроса в 1/1 и 2/2.

`gradeTestAnswer` проверяет UUID текущего размещения и ответ одного из шести
типов. `calculateTestResult` сравнивает баллы и проценты до округления.
При `require_all_sections` учитывай все разделы с порогами даже без общего
порога. Если применимых порогов нет, оставляй `passed` равным nil. В JSON
такого теста поле `is_passed` отсутствует. Шкала действует независимо от порогов.

Передавай в `testAttempts.creditedResult` ранее засчитанный результат и
очередную завершённую попытку. Правило `last` выбирает последнюю попытку,
`best` учитывает сначала успешность, затем точную долю баллов. При равенстве
остаётся предыдущая попытка целиком. Для выдачи используй `stateForPlayer`
и `resultForPlayer`. Непустую подсказку передавай
только в `state.question.hint` текущего вопроса. В ошибках запуска для
повреждённых данных вопроса указывай размещение и UUID вопроса.

При выключенном `show_result` в результате остаётся только `completion_message`.
В открытом результате `show_correct_answers` разрешает ответ, правильность
и решения. Для `gap_fill` и `numerical_fill_in_blank` версии 2 используй
`correct_conditions` с оператором и его операндами без UUID эталонов.
Для остальных вопросов, включая версию 1 в смешанном снимке, сохраняй
`correct_answers`. Поле `feedback` зависит от `show_feedback`, а `explanation`
доступно только при одновременном разрешении решений и обратной связи.

При `max_attempts > 1` отправляй ответ через `attempt` с текущим `item_id`.
Для `move` и `finish` передавай тот же `item_id` и `answer: null`.
В `testAttempt.answers` по UUID размещения хранится последняя оценка
со счётчиком отправок и блокировкой после правильного ответа или исчерпания
попыток. При одной попытке ответ по-прежнему сохраняется при переходе.

Для вопросов версии 2 с `settings.time_limit_seconds` запускай таймер при
первой выдаче через `testAttempt.issueQuestion`. В `attemptSection.questions`
сохраняются сроки по позициям каждого открытого раздела. При возврате и повторных попытках
`question_deadline` остаётся прежним даже при скрытом таймере. При совпадении
сроков приоритет у теста, затем у раздела, затем у вопроса. По истечении
времени вопроса `time_expired` и `answer_locked` становятся истинными.
Для перехода или завершения передавай `answer: null`. Последний принятый
ответ сохраняется. При запрете пропусков учитывай `section_expired` вместе
с `section_answered`, в число отвеченных включай только принятые ответы.

`previewSessions` хранит до 32 временных назначений в одном процессе.
Каждое привязано к UUID теста и администратора и хешу сессии.
В `previewSession` все попытки используют одну блокировку и общую версию состояния.
`previewAssignment` хранит снимок, настройки выборки и прохождения, счётчик
запусков и результаты последней и засчитанной попыток. `phase` различает
активную попытку, ожидание, доступный повторный запуск и окончательный итог.
Для `next_attempt`, `advance_wait` и `finalize` передавай в POST предпросмотра
только `action`, `preview_id` и `state_version`. После `start` и `next_attempt`
метрика `preview` в `Server-Timing` показывает реальную длительность подготовки.

У конструктора версии 2 блок `assignment` содержит `attempt_number`,
`attempt_limit`, `attempts_remaining`, `can_start_next` и `is_final`.
Пока идёт ожидание, `next_attempt_at` задаёт момент следующего запуска.
При `can_start_next` и заданном сроке назначения `start_before` задаёт
исключающую границу повторного запуска. В `useTimer` сверяй `state`
при её достижении и при возвращении на вкладку.
После окончательного завершения `attempts_remaining` равен нулю. Во время
прохождения выдавай `state` без результатов. После попытки `result` содержит
сводку последней попытки, а `credited_result` — `attempt_number` и разрешённые
показатели засчитанной попытки. Только при `is_final` в `credited_result`
доступны `sections` и разрешённый разбор. При `show_result: false`
не выдавай `credited_result`. У конструктора версии 1 сохраняй прежний формат
с единственным `result`, включая разрешённый разбор.

Для конструктора версии 2 `setPeriod` считает `completion_period_days` полными
сутками в UTC от первой попытки. При `hard` общий таймер ограничен сроком
назначения, при `soft` начатая вовремя попытка сохраняет собственный таймер.
При `require_full_time` остатка должно хватить на весь лимит, равенство допустимо.
В момент `startBefore` запуск уже запрещён. Проверяй срок и после подготовки варианта.
Все даты выдачи должны помещаться в RFC 3339, включая моделируемые таймеры.
Интервал отсчитывается от фактического завершения, включая тайм-аут.
Если к концу интервала запуск уже невозможен, сразу заверши назначение.

`advance_wait` переводит часы только к `nextAt` без расхода попытки.
В `previewClock` хранятся реальные и моделируемые показания на момент перехода.
Используй моделируемое время для `server_time`, таймеров и срока назначения,
реальное — для `lastActivity` и `expiresAt`. При запоздалой очистке отсчитывай
хранение итога от фактического момента окончательного завершения.

`testAttempt.advance` обрабатывает сроки до сверки версии и выполнения
`attemptCommand` через `testAttempt.submit`. Передавай одно и то же серверное
время в обе операции. `testAttempt.endSection` сохраняет причину и время
завершения раздела, а в конце прохождения вычисляет полный `result`.
В предпросмотре `complete` передаёт итог в `attemptSeries.recordResult` и
освобождает `previewSession.active`. До окончательного завершения
выдавай только сводку, разрешённый разбор храни для засчитанной попытки.
`beginAttempt` создаёт новые таймеры и ответы после успешной сборки варианта.
Для каждого `gap_fill` предусмотрено место под самый длинный эталон.
Сумма превышений этих размеров ограничена 4 МиБ на прохождение.
Общий срок назначения в памяти — до 24 часов. Без таймеров теста и раздела
действует лимит бездействия 30 минут во время прохождения. Срок хранения
итога 15 минут применяется только после окончательного завершения назначения.
`advanceAndCheckExpiry` проверяет время до приёма ответа и при ежеминутной
очистке. При 409
`test_preview_state_conflict` запроси `state`. При 410 нужен новый запуск.
Не записывай ответы и эталоны в журналы. Предпросмотр не создаёт записей
в таблицах тестирования и не входит в `useCardSession`.

В `admin/src/Tests/` используй `usePublication.js` и `publication.js` для
подтверждений, сохранения перед действием и повтора POST с прежним ключом.
При восстановлении сохрани черновик и исходную редакцию конструктора.
`testResponse.js` проверяет состояние и результат до показа в проигрывателе.
После обратной замены вопроса тип и редакцию выбирай согласованно через
`getNewerQuestion` в `structure.js` для запуска и следующих переходов.
`preview.js` формирует переходы и
перечитывает состояние после обрыва. `TestCard/Preview/usePreview.js`
запускает таймеры по кнопке «Начать» и закрывает прохождение через `close`.

## Этап 14. Расширенные вопросы и предпросмотр

См. [контракт вопроса](README.md#контракт-questionsdata-версии-2),
[смешанную публикацию](README.md#смешанная-публикация),
[попытки](README.md#попытки-ответа) и [матрицу разбора](README.md#результат-и-разбор).
Сохраняй версию 1 при обычных правках до первого использования новых полей.
`getQuestionBody` переводит карточку в версию 2 при явной записи,
`api/questions.go` запрещает обратный переход. При смене типа сохраняй
общие настройки, подсказку и объяснение. В `api/question_conditions.go`
разбирай только применимые операнды. Для версии 2 требуй оператор даже
в черновике. При активации проверяй все значения и наличие хотя бы одного
выполнимого числового условия. Для проверки пустоты текста в Admin используй
`hasQuestionText` из `conditions.js` с тем же набором Unicode `White_Space`,
что и у `strings.TrimSpace` в Go. При проверке ответа
достаточно одного совпавшего условия. Сравнивай `questionDecimal` в
миллионных долях, сохраняя включённые границы `range` и `tolerance`.

В `TestCard/Preview/` используй `Question/Attempts` для отправки и
`Question/Hint` для локального раскрытия подсказки. В `preview.js`
вызывай `getAttempt` только для нескольких попыток. При переходе через
`getTransition` предупреждай о потере неотправленных правок. При обрыве
или 409 перечитай `state` без повтора `attempt`. Ориентируйся на
`answer_locked` даже при положительном `attempts_remaining`.
`Timing/useTimer.js` отсчитывает время по `server_time` и `performance.now()`
и запрашивает состояние даже при `show_timer: false`. При запуске
`getTimerOrigin` учитывает момент отправки `start` или `next_attempt` и длительность подготовки
варианта из метрики `preview` заголовка `Server-Timing`, если она доступна.
Уточняй отсчёт по каждому ответу, включая `state` с прежней `state_version`.
При ранней сверке сохраняй ввод, пока сервер разрешает редактирование.
Учитывай только последний принятый ответ. Верный ответ с любой попытки приносит полную
стоимость размещения. В `Result/Review/Conditions` показывай только
разрешённые сервером условия, без обращения к банку за эталонами.

## Этап 15. Расширенный конструктор и повторные прохождения

Требуется миграция 012. Согласуй [поля конструктора](README.md#документы-jsonb-версии-2)
с `api/test_data.go` и `admin/src/Tests/helpers.js`. Старые тесты сохраняют
версию 1 до записи расширенных настроек. У теста версии 2 разделы могут
оставаться в версии 1. Используй [матрицу успешности](README.md#успешность-и-оценка)
и `test_threshold.go` для проверки достижимости каждого порога. Снимок 3/3
фиксирует состав до выборки, пороги и лимиты ответов. Восстановление любой
поддерживаемой публикации копирует её исходный формат.

В `api/test_preview_assignment.go` одно временное назначение охватывает
все попытки одного `preview_id`. В `api/test_preview_session.go` проверяй
сроки и общую `state_version` под блокировкой сессии. Для `best` сравнивай
успешность, затем точные доли перекрёстным умножением в `test_attempt_result.go`.
Для `last` допускай ухудшение. Разбор относится только к засчитанной попытке
после окончательного завершения. См. [пример двух попыток](README.md#две-попытки-одного-назначения).

В `preview.js` собирай запросы между попытками через `getAssignmentRequest`.
При потере ответа или 409 запрашивай `state`. Сверяй `preview_id`,
`state_version` и `assignment.attempt_number` до замены локального ввода.
После `next_attempt` сбрасывай данные редактора, подсказки и сроки других
позиций даже при совпадающем UUID размещения. `advance_wait` меняет только
моделируемые часы и версию состояния. Для отдельного запуска нужен новый
`start` с повторной проверкой сохранённых редакций.

Не записывай прохождения из предпросмотра в PostgreSQL.

## Этап 16. Постоянные прохождения

См. [внутренний контракт](README.md#внутренний-контракт-go) и
[примеры чтения БД](README.md#примеры-хранения-и-чтения). Используй общие
`testAttempt` и `attemptSeries` для предпросмотра и постоянного прохождения.
В `pgAttemptStore.transact(ctx, owner, cmd)` получай UUID сотрудника
из доверенного контекста отдельно от `assignmentCommand`.

1. В транзакции `READ COMMITTED` блокируй `test_assignments` по UUID
   назначения и сотрудника. До проверки редакции ищи подтверждение по
   `(assignment_id, request_id)`. При совпадении действия и отпечатка
   возвращай исходное подтверждение с актуальным состоянием. При другом
   содержимом возвращай `test_assignment_request_conflict`.
2. Читай закреплённый снимок `test_versions` через `readSnapshot`.
   Блокируй активные строки `test_assignment_attempts` по `attempt_number`,
   затем `test_assignment_answers` по `position`. Восстанавливай попытку через
   `attemptRecord.restore` без повторной выборки. Не загружай всю историю.
   При ошибке не подменяй сохранённые данные, не выводи ответы и эталоны в лог.
3. Бери `clock_timestamp()` после блокировок. При отставании часов от последней
   активности или уже сохранённых переходов откати транзакцию до выдачи вопроса.
   Обработай сроки через `advance`,
   затем проверь `expectedRevision` назначения и для `attempt`, `move`, `finish`
   также UUID попытки и размещения. При конфликте редакции сохрани вызванный
   таймером переход без запоздалого ответа. Для продолжения используй `state`.
   После фонового перехода первый вопрос раздела открывает `resume`.
4. При `start` повторно проверь окно после формирования варианта. При наступлении
   `due_at` до запуска зафиксируй `expired` даже при отказе в команде. При каждом
   запуске проверь диапазон даты окончания действия результата. Переведи
   назначение в `in_progress`. Триггер фиксирует кадровый снимок и защищает
   `time_limit_seconds` от изменений после первого запуска. Запиши
   попытку с `issued_count` и весь вариант через `pgx.Batch` в той же транзакции.
   При `next_attempt` сохрани первый `started_at` и действующий `effective_due_at`.
   В схеме 014 триггер `guard_test_attempt` копирует этот срок в новую попытку.
   Активную попытку восстанавливай со сроком заблокированного назначения.
   Этот запрос используется и в `migrate-013` до появления колонки у попытки.
   Для разбора закрытой попытки читай её собственный `effective_due_at`,
   в том числе при зачёте более раннего результата по `best`.
   Для пересчёта сроков используй `snapshotTest.assignmentDueAt` от первого
   запуска, `testAttempt.setDeadline` от начала текущей попытки и
   `storedAttemptStartBefore` для границы запуска с точностью PostgreSQL.
   При отключённом `reselect_questions` используй размещения первой попытки.
5. Запиши текущий ответ, затем событие `test_answer_attempts` до закрытия
   попытки. Не смешивай номер запуска, `sequence_number` события и номер
   расходуемой отправки. При лимите 1 последний равен SQL `NULL`.
   Закрытые попытки, их выдача, события и журнал неизменяемы.
6. Сохрани результаты разделов и выбери `credited_attempt_id` по `best` или
   `last`. Для диагностики сохраняй `is_passed IS NULL`. Между попытками
   назначение остаётся `in_progress`. При `finalize` или автоматическом
   завершении копируй итог засчитанной попытки целиком, отсчитывай
   `valid_until` от её завершения. Для аналитики используй
   [представления PostgreSQL](README.md#зачёт-и-представления-postgresql).
7. Добавь принятую изменяющую команду в `test_assignment_commands` в той же
   транзакции. Возвращай `assignmentReceipt` только после успешного `COMMIT`.
   Чтение `state`, фоновая обработка и отказы в журнал не попадают.

`attemptTimeoutWorker` в `main.go` сразу обрабатывает пропущенные сроки,
затем проверяет `next_timeout_at` и `due_at` отдельными партиями. Сохраняй
отдельную транзакцию на назначение и `FOR UPDATE SKIP LOCKED`. Не открывай
вопрос из фонового обработчика. `advance_wait` доступен только в предпросмотре.

## Этап 17. Управление назначениями тестов

См. [маршруты и примеры](README.md#управление-назначениями-в-admin),
[конфликты](README.md#повтор-запроса-и-конфликты) и
[порядок блокировок](README.md#порядок-блокировок-при-назначении).
В `api/main.go` подключены `registerTestAssignments` и `registerSelfAssignments`.
Кадровые закрепления остаются в `api/assignments.go` и `admin/src/Assignments/`.
Для тестов используй `api/test_assignment*.go` и `admin/src/TestAssignments/`.

1. В `pgAssignmentStore.transact` передавай ключ и данные из `readAssignmentRequest`,
   UUID из пути передавай отдельно. В `READ COMMITTED` сначала получи
   advisory-блокировку операции, затем отдельным запросом прочитай журнал.
   Для одинаковых автора, ключа, действия, UUID пути и нормализованного тела
   верни исходное подтверждение до проверки текущей редакции. При изменении
   запроса верни `test_assignment_request_conflict`. У Admin и Portal разные
   пространства ключей. У команд прохождения свой журнал `test_assignment_commands`.
2. Для новой выдачи бери разделяемую `adminLock`, затем `tests FOR SHARE`,
   `collaborators FOR NO KEY UPDATE` по UUID всех кандидатов и
   `test_assignments FOR SHARE` по `collaborator_id, assigned_at DESC, id DESC`.
   Учитывай также строки до 014, на которые не распространяется уникальный
   индекс открытых назначений. Внутри `apply` после ожидания отдельным запросом получи
   последний номер и выбранную публикацию `FOR SHARE`.
3. Сначала запиши назначения с общим `creation_operation_id` и отдельными
   ключами `op.assignmentKey`, затем подтверждение в `test_assignment_operations`.
   Для изменения сроков передай прежние и новые параметры. Ссылка на операцию
   проверяется при фиксации. Отдавай подтверждение только после `COMMIT`.

В `GET /admin/test-assignments/test-options` поиск по `q` учитывает название
и код текущего теста и последней публикации. В ответе — сведения из проверенной
публикации. Для предыдущих версий используй `GET /admin/tests/{id}/versions`.

Для Admin и Portal создавай общий `newAssignmentStore(pool)`. Состав и порядок
выборки определяет один запрос к БД. При совпадении UUID публикации можно
повторно использовать результат `readSnapshot` для выбора теста. Кэш хранит
по одной записи на тест без вопросов и ответов. Доступ сотрудника и сроки
проверяй при каждом запросе. При записи назначения проверяй полный снимок
под блокировками. Проверка общего кэша — `TestAssignments/Self/OptionCache`.

Для `POST /admin/test-assignments` и `POST /admin/test-assignments/{id}/reassign`
передавай `Idempotency-Key`, `test_version_id` и `expected_published_version`.
При первой выдаче нужны `test_id` и `collaborator_id`, при повторной — `revision`
исходного назначения. В обоих случаях HTTP 201 возвращает `operation_id`,
`assignment_id` и принятую `revision`. Повторная выдача создаёт новое
назначение с `previous_assignment_id`. Повторную попытку в том же назначении
запускает `next_attempt`. В Admin при обрыве сохрани объект запроса из
`getAssignmentRequest`. Если подтверждение уже получено, повтори только GET.

Для [самостоятельного назначения](README.md#самостоятельное-назначение-в-portal)
защищай `GET /portal/tests/self-options` и `POST /portal/tests/{id}/self-assign`
через `portal.RequireAuth`. В `pgAssignmentStore.create` передавай UUID теста
из пути и `assignmentSelfInput`. Получателя определяет
`op.collaboratorID` из сессии. После блокировки истории проверяй последнюю
публикацию и все выдачи этой версии, включая закрытые до миграции 014.
Перед первой записью повторно проверяй сессию по `sessionHashKey` и удерживай
блокировки `portal_credentials` и `portal_sessions` до фиксации.
В `portal/app.js` передавай в `setEmployee` идентификатор из портальной сессии.
При обрыве ответа форма хранит запрос с `Idempotency-Key` в памяти страницы
до подтверждения, отказа сервера или смены сотрудника. Выход и HTTP 401
очищают форму и отменяют текущие запросы. Проверки включены в
`tests/test-assignments.test.mjs` и `tests/auth-browser.mjs`.

Для [массового выбора](README.md#массовое-назначение) используй
`assignmentPreviewInput.eachRecipient` в `REPEATABLE READ READ ONLY` при
расчёте или под кадровой блокировкой при записи. Метод
проверяет существование выбранных объектов и передаёт кандидатов по одному
в порядке UUID сотрудника. `matched_by` содержит группы критериев, `matches`
считает разные пары группы и выбранного UUID. Две должности в одной выбранной
организации дают одно совпадение по организации. Решения — `first`, `reassign`
и `excluded`. Для повторной выдачи `eligibility.closedID` содержит последнее
закрытое назначение по `assigned_at DESC, id DESC`. Отсутствие доступа к Portal
отражается в `can_login` и не препятствует выдаче.

Для `POST /admin/test-assignments/bulk-preview` передавай параметры выдачи и
критерии в JSON, а `limit`, `offset` и `decision` (`all`, `recipients`, `excluded`)
в строке запроса. При `offset > 0` там же обязательна `preview_revision` первого
расчёта. `total` учитывает фильтр, `counts` и редакция охватывают всех кандидатов.
Для `POST /admin/test-assignments/bulk` добавь в JSON `preview_revision` и
`expected_count` из `counts.recipients`, в заголовки — `Idempotency-Key`.
Сверяй состав вместе с исключёнными кандидатами и историю назначений,
даже если число получателей осталось прежним. При `test_assignment_preview_changed`
повтори расчёт и запроси новое подтверждение.
При потере ответа повтори исходный запрос с тем же ключом.

Внутри `pgAssignmentStore.transact` вызывай `pgAttemptStore.prepareAdminChange`
до проверки `revision`. Метод блокирует назначение, активную попытку и вопросы,
читает серверное время и сохраняет переходы по таймерам без вызова `resume`.
При переходе верни `assignmentChange{timeAdvanced: true}`. Сервер зафиксирует
переход и вернёт конфликт без записи административной операции. При продлении
меняй `effective_due_at` и `expires_at` назначения и активной попытки вместе.
Закрытые попытки сохраняют прежние сроки. Между попытками пересчитай
`next_timeout_at` через `lockedAssignment.startBefore`, сохраняя `next_attempt_at`.

Для `POST /admin/test-assignments/{id}/cancel` передавай `Idempotency-Key`,
`revision` и непустую причину `reason`. В `applyAdminChange` после обработки
таймеров сначала закрывай активную попытку, затем назначение.
В обе строки записывай одинаковое время `finished_at`.
Не вызывай `finalize`. В `GET /admin/test-assignments/{id}/history` учитывай
ссылки `assignment_id` и `creation_operation_id` без дублирования записей.
Для массовой выдачи `previous_assignment_id` индивидуален для каждого получателя.

Для [списка и карточки назначений](README.md#список-и-карточка-назначения)
используй `pgAssignmentStore.readAssignments`. Одна команда SQL читает
`v_test_assignments`, общее количество и параметры уникальных публикаций страницы.
Для расчёта доступности сверяй UUID теста и редакцию снимка с `test_id`
и `source_revision` публикации. Для автора самостоятельного назначения
открывай карточку сотрудника по `collaborator_id`.
Время `statement_timestamp()` общее для всех строк. В административном GET
не вызывай `pgAttemptStore.state`, поскольку он может изменить прохождение
и открыть вопрос. В поиске используй ФИО из представления, логин и код
из `collaborators`, логин автора из операции создания при её наличии.

## Этап 18. Проигрыватель тестов в Portal

См. [путь сотрудника](README.md#от-назначения-до-результата),
[команды JSON](README.md#команды-проигрывателя) и
[повтор после обрыва](README.md#потеря-подтверждения-и-конфликты).
Сам проигрыватель работает со схемы 014. Для результатов нужна 015.
После подготовки БД запусти
`docker compose up -d --build --wait api admin portal` с обоими origin
в `AUTH_ALLOWED_ORIGINS`. Открой `http://localhost:8081` под сотрудником
с доступом в Portal и назначенным тестом. Статику обслуживает Nginx.
Префикс `/api` указывает браузер. В `api/main.go` маршруты без префикса
регистрируют `registerPortalPlayerRead` и `registerPortalPlayer`.

В `GET /portal/test-assignments` и `GET /portal/test-assignments/{id}`
ограничивай выборку сотрудником из сессии Portal до пагинации и подсчёта
`total`. Для Admin и Portal используй общие `assignmentPageSQL` и
`scanAssignmentPage`. Инструкцию читай через `testPublication.readSnapshot`
по UUID закреплённой версии только для `assigned` и `in_progress`.
Оба GET работают без вызова `pgAttemptStore.state`. При повреждённых настройках
публикации сохраняй согласованные счётчики и отключай действия в `fillProgress`,
чтобы недоступная строка не блокировала проверку всей страницы в Portal.

Для `POST /portal/test-assignments/{id}/play` используй `portal.RequireAuth`
и `pgAttemptStore.transact` с владельцем из сессии. Лимит тела 1 МиБ
действует на точном пути команды с UUID. После блокировки данных прохождения
и до обработки таймеров вызывай `lockPortalSession` из `api/portal.go`.
Эту же проверку использует самостоятельное назначение. При смене логина
или увольнении вместе со сменой пароля оставляй отзыв сессий за
`setPortalPassword`. Как и `lockPortalSession`, он сначала блокирует
`portal_credentials`, затем `portal_sessions`. В Portal выдавай
`portalPlayerResponse` без загрузки подробного разбора закрытых попыток.
В `parsePortalPlayerCommand` принимай только `action` для `state`. Для
`start`, `next_attempt`, `finalize`, `attempt`, `move`, `finish` требуй
`request_id` и `expected_revision`. Последние три также требуют `attempt_id`,
`item_id` и `answer`. Для `move` нужна одна цель — `position` или `next_section: true`.
Подтверждение относится к записи в `test_assignment_commands`. При повторе
сверяй `accepted_attempt_id` с исходной командой. Текущая попытка может быть
другой или уже завершиться. Не возвращай полный снимок, будущие вопросы,
эталоны, кадровые данные и техническое содержимое ошибок.

Для «Моих тестов» используй `createPlayerSession`. После подтверждения
самостоятельного назначения обновляй первую страницу и открывай инструкцию
по `assignment_id` из подтверждения только по выбору сотрудника. Для действий
используй флаги свежей инструкции. Продолжение требует явной команды `state`.
При проверке сессии и ошибке проверки закрывай оба диалога проигрывателя.
При повторном возврате на вкладку замени незавершённую проверку сессии
новой через `createAuth`. Не прерывай вход и выход. Возвращай ввод только
после подтверждения того же сотрудника последней проверкой. Если чтение
ответа `me` оборвалось или в нём нет идентификатора, сохраняй ввод и команду
в памяти до повторной проверки. HTTP 401 обрабатывай независимо от тела ответа.
При смене сотрудника вызывай `setEmployee` для обеих форм, при HTTP 401
передавай управление проверке авторизации Portal через `onExpired`. Храни
подтверждение, локальный ввод и сериализованную команду раздельно в памяти.
После обрыва `retry()` повторяет исходное тело с прежним `request_id`.
При HTTP 409 читай `state` без повторной отправки ответа. Для текущего состояния
используй `revision`, поскольку `accepted_revision` может относиться к более ранней попытке.
Сохраняй ввод при сверке `state` только для того же сотрудника, назначения,
активной попытки и доступного для изменения вопроса. Если изменились и
черновик, и принятый ответ, блокируй запись до явного выбора через
`resolveAnswer`. При повторной сверке сохраняй нерешённый конфликт.
При `dirty` или `pending` оставляй защиту `beforeunload`.
Не сохраняй ответы в `localStorage`. После
перезагрузки страницы или перезапуска API восстанавливай принятый прогресс
из PostgreSQL через `state`.

В `questionEditor(state, onEdit, input)` передавай текущий ввод сессии.
По умолчанию редактор восстанавливает `state.answer`. При чтении `legacy`
сопоставляй UUID без учёта регистра и используй в ответе написание из варианта.
При блокировке или истечении времени показывай только принятый ответ.
Для подготовки ответа
используй `serializeAnswer(question, input)`. Число до отправки хранится строкой,
неподтверждённая перестановка — в `unconfirmedOrder`. Только после подтверждения
появляется `ordered_ids`, в том числе для исходного порядка. Пустой ответ даёт
`null`, а неполные пары, незавершённое число и неподтверждённый порядок требуют
исправления или явной очистки.

В активной попытке `createPlayer` показывает текущий вопрос в модальном
диалоге. Для переходов используй `transition` из `navigation.js`. При одной
отправке `move` и `finish` сохраняют ввод. При нескольких отправках ответ
принимает `attempt`. После подтверждения разрешай следующую отправку
только при изменении ответа. При переходе передавай `null`. Для заблокированного
вопроса также передавай `null`. Истёкшая позиция разрешает переход даже
при запрете пропуска, но без принятого ответа не увеличивает прогресс.
Выход через кнопку или Esc после подтверждения возвращает сотрудника
в список без отправки команды завершения.

Отсчёт в `playerTiming` строится по `server_time` и `performance.now()`.
Учитывай `test_deadline`, `section_deadline`, `question_deadline` и известные
сроки ранее открытых вопросов раздела даже при `show_timer: false`.
На ближайшей границе, при возврате на вкладку и восстановлении связи запрашивай
`state`. Если при возврате запрос уже выполняется, отложи одну сверку
до его завершения. Неподтверждённую запись повторяет только сотрудник.
Локальный черновик по таймеру не отправляй. Применяй сроки из нового
ответа, в том числе после продления. Порядок обработки определяет сервер.
При совпадении сроков тест имеет приоритет над разделом, раздел над вопросом.

После завершения попытки `createPlayer` показывает `completion` в том же диалоге.
Между попытками действие «Открыть итоги попытки» в инструкции запрашивает
`state`. При наступлении `next_attempt_at` или `start_before` также запрашивай
`state`. Доступность повтора может измениться без смены `revision`. Действия
`next_attempt` и `finalize` запускает только сотрудник. При правиле `last`
предупреждай о риске ухудшить результат, при отказе от попыток запрашивай
подтверждение. Для сводки используй только выданные поля `result` и
`credited_result`. Отсутствие `is_passed` не означает неуспех.

При `show_result: false` в `result` остаётся только `completion_message`,
`credited_result` отсутствует. После аннулирования эти же ограничения действуют
для `state` и повторов команд. При возврате на вкладку сверяй через `state`
и окончательную сводку открытого проигрывателя. До успешного ответа скрывай
предыдущие показатели. Сохраняй исходное подтверждение, в `result`
возвращай только сообщение «Результат аннулирован». Подробный разбор доступен
отдельным GET после окончательного завершения. При `show_feedback` без
`show_correct_answers` исключай ответ, правильность, решения и объяснение.
Статистика, аналитические отчёты, диаграммы и экспорт относятся к этапу 20.

## Этап 19. Результаты и протоколы тестирования

Функциональность реализована на схеме 015. В `api/main.go` подключены
`registerTestResults` и `registerPortalResults`. См. [пути и фильтры Admin](README.md#справочник-и-карточка-результата-через-api),
[матрицу Portal](README.md#результат-в-portal), [повтор операции](README.md#аннулирование-результата)
и [ошибки](README.md#ошибки-api-результатов).

### Чтение истории

- UUID результата совпадает с UUID окончательно завершённого назначения.
  Для Admin читай `v_test_assignments` с `status='completed'` и попытку по
  `credited_attempt_id`. В `v_test_results` нет аннулированных записей.
  Время завершения и редакция относятся к назначению, длительность, причина
  завершения и показатели — к засчитанной попытке. Сравнивай `valid_until`
  с `statement_timestamp()`. Состояние `invalidated` имеет приоритет над `expired`.
- Используй снимок сотрудника при первом запуске и закреплённую версию теста.
  Для поиска по публикации бери название и код из `test_versions.data`.
  В GET результатов не вызывай `state`, `advance`, `resume` или `issueQuestion`.
  При чтении разделов сопоставляй `attemptData.Results` по UUID. Сверяй
  суммы баллов и максимумов с попыткой, максимумы разделов с выдачей.
  Пропуск итогов допустим только для закрытых до 013 попыток с
  `legacy: true`, `current_position IS NULL` и без времён разделов. Сохраняй
  различие между диагностикой и неуспехом, не вычисляй зачёт по округлённому
  проценту. Для чисел используй `testNumber`, `parseTestJSON` и `parsePlayerJSON`.
- В протоколе проверяй фактический состав варианта через `restoreIssuedVariant`.
  Загружай документы и события страницами в одном снимке `REPEATABLE READ`.
  Для истории найди строку выдачи по назначению, попытке и `item_id`, затем
  читай события по `assignment_answer_id` в порядке `sequence_number`.
  У старых закрытых попыток `legacy` могут отсутствовать разделы, выдача,
  порядок вариантов, время и оценка. Не дополняй пробелы текущим состоянием
  банка. Для повреждённых современных данных возвращай `test_result_invalid_data`.
- В Portal сначала заблокируй завершённое назначение владельца через `FOR SHARE`,
  затем проверь сессию через `lockPortalSession`. После SQLSTATE `40001`
  начни чтение с проверки прав. Для каждой страницы применяй настройки
  публикации и отдельные структуры Portal. При скрытом или аннулированном
  результате возвращай только сообщение, для подробностей — 404. Разбор
  ограничен зачётом. Не включай в него историю событий, баллы вопроса
  и служебные данные. Сохраняй `Cache-Control: no-store`.

### Аннулирование и клиентское состояние

- Проверяй запрос через `readAssignmentRequest`. В `pgAssignmentStore.transact`
  сначала проверь повтор по автору и ключу, затем заблокируй назначение
  `FOR UPDATE`. Проверь статус, редакцию и отсутствие аннулирования. Запиши
  изменение и операцию с редакцией из `UPDATE RETURNING` до одного `COMMIT`.
  `guard_invalidation` сверяет автора, причину и редакцию, `check_invalidation`
  требует подтверждение, `ix_test_operations_invalidate` исключает дубликат.
  Сохраняй `legacy_invalidation` отдельно от страниц истории и счётчика.
- В Admin используй `RecordDialog`, `RecordCard` и `RelatedRecords`.
  Открывай страницу засчитанной попытки. При смене выбора отменяй устаревшие
  запросы. До подтверждения сохраняй ключ и тело в `useCardSession` для того
  же администратора, после подтверждения повторяй только чтение. Обновляй
  списки результатов и назначений без потери родительских черновиков.
- В Portal передавай в `createResultSession` изменения авторизации. Пока
  идёт проверка, оставляй только позицию. После 404 при запросе подробностей
  перечитай итог один раз. При смене сотрудника очисти модель. При возврате
  восстанови страницу «Моих тестов» и фокус на кнопке назначения.

## Проверки и обновление модулей тестирования

Выполни [команды приёмки](README.md#проверки-банка-вопросов-и-конструктора)
напрямую. Используй отдельный PostgreSQL 17 с уникальным `COMPOSE_PROJECT_NAME`,
отдельным `COMPOSE_FILE`, тестовым `DB_PASSWORD` и `AUTH_TEST_DATABASE_URL` на БД
`postgres` через `127.0.0.1`. Проверь метки проекта и тома, версию, право `CREATE DATABASE` и
единственную публикацию порта. Замени список портов через `!override`.
Запусти по очереди `check-schema.sh`, `check-auth-schema.sh` и
`check-testing-schema.sh` из `scripts/`. Удали ресурсы тестового стенда после
прогона. Не используй рабочий проект `corporate-lms` и его том `pgdata`.

Из `api/` выполни `go test -race ./...`, `go build ./...`, `go vet ./...` и
`go test -race -count=1 -v -run '^TestPostgresSessions$' .`, затем
`go test -race -count=1 -v -run '^TestBuilderPostgresReadiness$' .`.
Для сверки `v_tests` с API нужен PASS `TestBuilderPostgresReadiness`. Требуется явный
PASS для `TestPostgresSessions` и его подгрупп `Questions`, `Tests`, `Snapshots`,
`Publications`, `Versions`, `Restore`, `Preview`, `Attempts`, `Attempts/Upgrade013`,
`TestAssignments` и `TestAssignments/Upgrade014`. Также проверь явный PASS для
`TestPostgresSessions/PortalPlayer` и его подгрупп `Read`, `Commands`, `Resume`,
`AnswerTypes`, `Navigation`, `Timeouts`, `Series`, `Security`, `Concurrency`,
`Locks`, `Rollback` и `README`. Проверь PASS `TestPostgresSessions/TestResults`
и всех подгрупп — `Upgrade015`, `Read`, `Attempts`, `Sections`, `Protocol`,
`Events`, `Legacy`, `Invalidate`, `Portal`, `Security`, `Concurrency`, `Locks`,
`Rollback`, `README`. Для переходов между версиями схемы используй
`newEmptyTestDatabase` и последовательные миграции. Для `Questions/Search`,
`Tests`, `Publications`, `Preview`, `Attempts`, `TestAssignments`, `PortalPlayer`
и `TestResults` в остальных сценариях используй отдельные БД через `newTestDatabase` с очисткой через `t.Cleanup`.
В `TestPostgresSessions` создавай для каждой группы верхнего уровня отдельный
`postgresTestContext(t)` с двухминутным тайм-аутом.

Отдельно прогони постоянные прохождения и повтори конкурентные сценарии из `api/`.

```bash
go test -race -count=1 -v -run '^TestPostgresSessions$/^Attempts$' .
go test -race -count=1 -v -run '^TestPostgresSessions$/^TestAssignments$' .
go test -race -count=1 -v -run '^TestPostgresSessions$/^PortalPlayer$' .
go test -race -count=1 -v -run '^TestPostgresSessions$/^TestResults$' .
go test -race -count=10 -v -run '^TestPostgresSessions$/^TestResults$/^(Concurrency|Locks|Rollback)$' .
go test -race -count=10 -v -run '^TestPostgresSessions$/^TestAssignments$/^(Concurrency|Locks|Rollback)$' .
go test -race -count=10 -v -run '^TestPostgresSessions$/^Attempts$/^(Concurrency|Locks|Timeouts)$|^TestPreview.*Concurrent$' .
go test -race -count=10 -v -run '^TestPostgresSessions$/^PortalPlayer$/^(Concurrency|Locks|Rollback|Timeouts)$' .
```

Сохраняй разметку примеров README. `api/question_data_test.go` и
`tests/questions.test.mjs` читают по одному блоку `json question` каждого типа
и два блока `json question-v2` с именами `text` и `number`.
`api/test_data_test.go` и `tests/test-builder.test.mjs` проверяют девять блоков
`json test-builder`. Пример `extended` связан с `extended-publish`,
`extended-published`, `extended-version` и шестью парами запросов и ответов `sequence`.
Примеры `json test-publication` и `json test-preview`
проверяются в `api/test_snapshot_test.go`, `api/test_publish_test.go`,
`api/test_preview_test.go`, `tests/test-publication.test.mjs` и `tests/test-preview.test.mjs`.
Для `json test-attempt` сохраняй блоки `order`, `active`, `history`, `result`.
`TestAttemptDataREADME` проверяет формат и восстановление, а
`TestPostgresSessions/Attempts/README` повторяет `sequence` с PostgreSQL,
выполняет запросы `sql test-attempt` с параметром `$1` и сверяет JSON.

Для `json test-assignment` сохраняй запросы `create`, `update`, `extend`,
`cancel`, `reassign`, `self`, `bulk-preview`, `bulk` и ответы `created`,
`preview`, `bulk-created`, `conflict`. `TestAssignmentREADME` пропускает
запросы через HTTP-фильтр Go и сверяет решения, редакции и счётчики.
В `tests/test-assignments.test.mjs` используй `readmeExamples().assignment`
для проверки сериализации Admin и Portal. Следующие команды запускают
проверки этих примеров из корня без БД.

```bash
(cd api && go test -count=1 -run '^TestAssignmentREADME$' .)
node --test --test-name-pattern=README tests/test-assignments.test.mjs
```

Для `json test-player` сохраняй блоки `list`, `instruction`, `sequence`,
`replay`, `conflict` и `hidden`. `TestPortalPlayerREADME` сверяет их с контрактом
Go и публикацией «Меры длины». В `tests/test-player.test.mjs` используй
`readmeExamples().player` для проверки сериализации команд и ответов.
В группе `TestPostgresSessions/PortalPlayer/README` подгруппа `Preview`
сверяет общий сценарий с предпросмотром, `Player` воспроизводит запросы
из README через API и PostgreSQL, `Hidden` проверяет скрытие итогов.

```bash
(cd api && go test -count=1 -run '^TestPortalPlayerREADME$' .)
node --test --test-name-pattern=README tests/test-player.test.mjs
# На изолированном PostgreSQL 17 с AUTH_TEST_DATABASE_URL
(cd api && go test -race -count=1 -v -run '^TestPostgresSessions$/^PortalPlayer$/^README$' .)
```

Для `json test-result` сохраняй 14 блоков — `list`, `card`, `attempts`, `sections`,
`protocol`, `events`, `portal`, `portal-attempts`, `review`, `hidden`, `invalidate`,
`confirmation`, `conflict`, `invalidated`. Согласуй их с `test-publication extended-published`,
`test-player sequence`, `test-attempt history` и `test-attempt result`. В JavaScript
используй `readmeExamples().result`. Сценарий `TestResults/README` проверяет
ответы для двух попыток «Мер длины», доступ после аннулирования, повтор
подтверждения, конфликт и единственную запись в журнале.

```bash
(cd api && go test -count=1 -run '^TestResultREADME$' .)
node --test --test-name-pattern=README tests/test-results.test.mjs
# На изолированном PostgreSQL 17 с AUTH_TEST_DATABASE_URL
(cd api && go test -race -count=1 -v -run '^TestPostgresSessions$/^TestResults$/^README$' .)
```

После `npm run build` в `admin/` запусти из корня восемь наборов `node --test`
для `auth`, `questions`, `test-builder`, `test-publication`, `test-preview`,
`test-assignments`, `test-player` и `test-results`.
Выполни `./tests/coverage.sh`, `./scripts/check-question-coverage.sh`,
`./scripts/check-test-builder-coverage.sh`, `./scripts/check-test-publication-coverage.sh`,
`./scripts/check-test-attempt-coverage.sh`, `./scripts/check-test-assignment-coverage.sh`,
`./scripts/check-test-player-coverage.sh` и `./scripts/check-test-result-coverage.sh`.
Порог каждого модуля — 80% операторов Go до округления.
Для банка, конструктора, публикаций, назначений, проигрывателя и результатов
отдельно требуется 80% строк JavaScript по LCOV до округления.
В основной состав проигрывателя входят три производственных
файла `api/test_portal_player*.go` и все `portal/test-player/*.js`. Общие файлы
Go и `portal/app.js`, `portal/self-assignment.js` обязательны в отчётах,
исключай их из расчёта порога проигрывателя.
В `scripts/check-test-result-coverage.sh` для результатов учитывай
производственные `api/test_results*.go`,
`api/test_portal_results*.go`, файлы `.js` в `admin/src/TestResults/` без
реэкспортов `index.js` и все `portal/test-results/*.js`. Общие файлы из
`shared_server` и `shared_client` обязательны в отчётах и не влияют на порог.
`api/test_result.go` входит в расчёт публикаций и предпросмотра.
Запусти одиннадцать наборов `*-browser.mjs`, включая `node tests/test-player-browser.mjs`
и `node tests/test-results-browser.mjs`, и семь сценариев `*-e2e.mjs` для вопросов,
конструктора, публикаций, предпросмотра, назначений, прохождений и результатов
с Firefox, Nginx, Go API и временными БД
без подмены запросов. В `node tests/test-assignments-e2e.mjs` сохрани процесс
`TestAssignmentAttemptProcess`. В `node tests/test-player-e2e.mjs` используй
публичные маршруты через второй Nginx с `withPortal`. В `node tests/test-results-e2e.mjs`
сверяй исторические данные обоих интерфейсов с SQL до и после аннулирования.
В конце выполни `git diff --check`.
Пропущенные проверки в приёмку не засчитывай.

Для [перехода на 013](README.md#переход-на-миграцию-013) согласуй одно окно
обслуживания. При обновлении с 011 сначала [примени 012 отдельно](README.md#обновление-сервера-до-этапа-15).
Останови Portal, Admin, API и остальные источники записи, сохрани `pgdata`, проверь копию восстановлением
и пробной миграцией в отдельной БД. Разбери указанные при ошибке UUID.
Не обнуляй прогресс и не восстанавливай неизвестные ответы по догадке.
Перенесённая попытка `legacy` допускает только один запуск. Чтобы остановиться
на 013 для сверки, используй `migrate-013` из README. Штатный скрипт применяет
сразу все оставшиеся миграции.

Для [перехода на 014](README.md#переход-на-миграцию-014) сохрани отдельную
копию заполненной схемы 013 и восстанови её в проверочной БД. Выполни пробную
миграцию в одной транзакции. Сравни `audit014` до и после перехода, вызови
`check014` для проверки исторических сроков, ссылок и триггеров. Для остановки
на 014 используй скрипт и миграции из `d4bd39a` по инструкции README.

Для [перехода на 015](README.md#переход-на-миграцию-015) оставь запись
остановленной. Сделай отдельную копию заполненной схемы 014 и проверь
восстановление в пустой БД. Сравни `audit015` до и после восстановления,
пробного перехода и штатного `./scripts/migrate.sh`. Проверь `check015`
на копии и на обновлённой БД до запуска обработчика сроков. Запусти оба
Nginx вместе с API, проверь `/health`, `/api/health` через Portal, вход
в оба интерфейса, карточки и протоколы. Для отката после фиксации восстанови
проверенную копию 014 в новую БД и отдельно учти последующие изменения.
Сохрани исходную БД и том `pgdata`.
