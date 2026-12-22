// Из корня после установки зависимостей Admin и Playwright Firefox:
// source .env.questions-pg17 && node tests/questions-e2e.mjs
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { isIPv4 } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'
import { firefox } from '../admin/node_modules/playwright/index.mjs'

const root = resolve(import.meta.dirname, '..')
const database = 'llms_questions_' + randomUUID().replaceAll('-', '')
const image = 'docker.io/library/nginx:stable-alpine'
const cleanup = []

function run(command, args, options = {}) {
    return execFileSync(command, args, {
        cwd: root, encoding: 'utf8', timeout: 120000, ...options
    }).trim()
}

function docker(...args) {
    return run('docker', args)
}

function checkStand() {
    const { COMPOSE_PROJECT_NAME: project, COMPOSE_FILE, AUTH_TEST_DATABASE_URL } =
        process.env
    assert.ok(project && project !== 'corporate-lms' && COMPOSE_FILE,
        'Нужен отдельный Compose-проект PostgreSQL 17 из Task 5')
    assert.ok(URL.canParse(AUTH_TEST_DATABASE_URL), 'Нужен AUTH_TEST_DATABASE_URL')
    const url = new URL(AUTH_TEST_DATABASE_URL)
    assert.ok(['postgres:', 'postgresql:'].includes(url.protocol))
    assert.equal(url.hostname, '127.0.0.1')
    assert.equal(url.pathname, '/postgres')
    assert.ok(url.search === '?sslmode=disable', 'Ожидается только sslmode=disable')
    const password = decodeURIComponent(url.password)
    assert.ok(url.username && password && password === process.env.DB_PASSWORD,
        'Требуются параметры тестового сервиса db')

    const id = docker('compose', 'ps', '-q', 'db')
    assert.ok(id, 'Тестовый сервис db не запущен')
    assert.equal(docker('compose', 'port', 'db', '5432'), url.host)
    const [db] = JSON.parse(docker('inspect', id))
    const label = 'com.docker.compose.project'
    assert.equal(db.Config.Labels[label], project)
    const data = db.Mounts.find(m => m.Destination === '/var/lib/postgresql/data')
    assert.equal(data?.Type, 'volume')
    assert.ok(!['pgdata', 'corporate-lms_pgdata'].includes(data.Name))
    const [volume] = JSON.parse(docker('volume', 'inspect', data.Name))
    assert.equal(volume.Labels[label], project)
    const network = project + '_default'
    const host = db.NetworkSettings.Networks[network]?.IPAddress
    assert.ok(isIPv4(host), 'Нет адреса db в тестовой сети')
    return { url, host, network }
}

function postgres(url) {
    const connection = {
        PGHOST: url.hostname, PGPORT: url.port, PGSSLMODE: 'disable',
        PGUSER: decodeURIComponent(url.username),
        PGPASSWORD: decodeURIComponent(url.password),
        PGCONNECT_TIMEOUT: '5'
    }
    function sql(input, name = database) {
        const env = { PATH: process.env.PATH, ...connection, PGDATABASE: name }
        return run('psql', ['-XAtqw', '-v', 'ON_ERROR_STOP=1'], {
            input, env, timeout: 30000
        })
    }

    const service = sql(`SELECT current_database(),
        current_setting('server_version_num')::int / 10000, rolcreatedb OR rolsuper
        FROM pg_roles WHERE rolname = current_user`, 'postgres')
    assert.equal(service, 'postgres|17|t')
    sql('CREATE DATABASE ' + database, 'postgres')
    cleanup.push(() => sql('DROP DATABASE ' + database + ' WITH (FORCE)', 'postgres'))
    assert.equal(sql('SELECT current_database()'), database)
    return { connection, sql }
}

function bootstrap(url, sql) {
    sql(readFileSync(join(root, 'postgres/schema.sql')))
    const child = new URL(url)
    child.pathname = '/' + database
    const args = ['test', '-count=1', '-v', '-run', '^TestBootstrapProcess$', '.']
    const output = run('go', args, {
        cwd: join(root, 'api'),
        env: { ...process.env, LMS_BOOTSTRAP_TEST_URL: child.href }
    })
    assert.match(output, /--- PASS: TestBootstrapProcess /)
    assert.doesNotMatch(output, /ADMIN_ALREADY_EXISTS/)
    assert.equal(sql('SELECT login, role, is_active FROM accounts'), 'bootstrap|admin|t')
}

function startContainer(args, env = {}) {
    const id = run('docker', ['create', ...args, image], {
        env: { ...process.env, ...env }
    })
    cleanup.push(() => docker('rm', '-f', id))
    docker('start', id)
    return id
}

function originFor(id, port) {
    const address = docker('port', id, String(port))
    assert.match(address, /^127\.0\.0\.1:\d+$/)
    return 'http://' + address
}

async function ready(url) {
    const deadline = Date.now() + 20000
    while (true) {
        try {
            const response = await fetch(url, { signal: AbortSignal.timeout(2000) })
            if (!response.ok) {
                throw new Error('HTTP ' + response.status)
            }
            return await response.text()
        } catch (error) {
            if (Date.now() >= deadline) {
                throw new Error('Сервис недоступен ' + url, { cause: error })
            }
            await sleep(200)
        }
    }
}

async function startServices(stand, connection, sql) {
    const dir = mkdtempSync(join(tmpdir(), 'llms-questions-e2e-'))
    cleanup.push(() => rmSync(dir, { recursive: true, force: true }))
    const dist = join(dir, 'dist')
    const binary = join(dir, 'server')
    run('npm', ['run', 'build', '--', '--outDir', dist, '--emptyOutDir'], {
        cwd: join(root, 'admin')
    })
    run('go', ['build', '-trimpath', '-o', binary, '.'], {
        cwd: join(root, 'api'),
        env: { ...process.env, CGO_ENABLED: '0', GOOS: 'linux' }
    })

    // Общее сетевое пространство даёт Nginx адрес api:8080 без изменения
    // штатного конфига и резервирует оба локальных порта до запуска Go.
    const config = join(root, 'admin/nginx/default.conf')
    const nginx = startContainer([
        '--network', stand.network, '--add-host', 'api:127.0.0.1',
        '-p', '127.0.0.1::80', '-p', '127.0.0.1::8080',
        '-v', dist + ':/usr/share/nginx/html:ro',
        '-v', config + ':/etc/nginx/conf.d/default.conf:ro'
    ])
    const origin = originFor(nginx, 80)
    const api = originFor(nginx, 8080)
    const env = {
        ...connection, PGHOST: stand.host, PGPORT: '5432', PGDATABASE: database,
        PGAPPNAME: database, AUTH_ALLOWED_ORIGINS: origin
    }
    startContainer([
        '--network', 'container:' + nginx, '--user', '65534:65534',
        '-v', binary + ':/server:ro', '--entrypoint', '/server',
        ...Object.keys(env).flatMap(name => ['-e', name])
    ], env)

    assert.equal(await ready(origin), readFileSync(join(dist, 'index.html'), 'utf8'))
    for (const url of [api + '/health', origin + '/api/health']) {
        assert.deepEqual(JSON.parse(await ready(url)), {
            status: 'ok', database: 'connected'
        })
    }
    // Успешный Ping сам по себе не подтверждает, какую базу использует API.
    assert.equal(sql(`SELECT bool_and(datname = current_database())
        FROM pg_stat_activity WHERE application_name = '${database}'`), 't')
    return origin
}

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

const title = 'Города России'
const content = 'Какой город является столицей России?\nВыберите один вариант.'
const questionUUID = /^[a-f\d]{8}-[a-f\d]{4}-8[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/
const answerUUID = /^[a-f\d]{8}-[a-f\d]{4}-4[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/

function readQuestion(sql) {
    const rows = JSON.parse(sql(`SELECT coalesce(json_agg(q), '[]') FROM (
        SELECT id, revision, created_by, updated_by, code, title, type,
               content, default_points, status, data FROM questions
    ) q`))
    assert.equal(rows.length, 1, 'После сохранения должна остаться одна запись')
    return rows[0]
}

function addPlacement(sql, override = false) {
    const test = override ? "('Т02', 'История')" : "('Т01', 'География')"
    const points = override ? '5' : 'NULL'
    const inserted = sql(`WITH added AS (
            INSERT INTO tests(code, name) VALUES ${test} RETURNING id
        ), section AS (
            INSERT INTO test_sections(test_id, name, sort_order)
            SELECT id, 'Столицы', 1 FROM added RETURNING test_id, id
        )
        INSERT INTO test_questions(test_id, section_id, question_id, sort_order, points)
        SELECT s.test_id, s.id, q.id, 1, ${points}
        FROM section s CROSS JOIN questions q WHERE q.status = 'active'
        RETURNING question_id`)
    assert.match(inserted, questionUUID)
}

async function openBank(page) {
    await button(page, 'Тестирование').click()
    await button(page, 'База вопросов').click()
}

function questionUI(page) {
    const card = page.getByRole('dialog').first()
    const field = name => {
        const role = name === 'Статус' ? 'combobox' : 'textbox'
        return card.getByRole(role, { name, exact: true })
    }
    const group = i => card.getByRole('group', { name: 'Ответ ' + i, exact: true })
    const answer = i => group(i).getByRole('textbox', { name: 'Ответ', exact: true })
    const correct = i => group(i).getByRole('radio', { name: 'Правильный ответ' })
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const saved = card.getByText('Вопрос сохранён')
    const row = page.getByRole('row', { name: title, exact: true })
    const empty = page.getByText('Записей не найдено.')
    const search = page.getByRole('textbox', { name: 'Поиск', exact: true })
    return { card, field, answer, correct, save, finish, saved, row, empty, search }
}

async function createDraft(ui, sql) {
    const { card, field, answer, save, finish, saved } = ui
    await field('Код').fill('00042')
    await field('Заголовок').fill(title)
    await save.click()
    await saved.waitFor()
    const created = readQuestion(sql)
    assert.match(created.id, questionUUID)
    const expected = {
        id: created.id, revision: 1, created_by: 'bootstrap', updated_by: 'bootstrap',
        code: '00042', title, type: 'multiple_choice', status: 'draft',
        content: null, default_points: 1,
        data: {
            schema_version: 1, answers: [], settings: { shuffle_answers: false },
            grading: {}, feedback: { correct: '', incorrect: '' }, comment: ''
        }
    }
    assert.deepEqual(created, expected)

    const texts = ['Москв', 'Казань']
    for (const [i, text] of texts.entries()) {
        await button(card, 'Добавить ответ').click()
        await answer(i + 1).fill(text)
    }
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    const updated = readQuestion(sql)
    const ids = updated.data.answers.map(a => a.id)
    assert.equal(new Set(ids).size, 2)
    expected.data.answers = texts.map((text, i) => {
        assert.match(ids[i], answerUUID)
        return { id: ids[i], text, is_correct: false }
    })
    expected.revision = 2
    assert.deepEqual(updated, expected)
    return expected
}

async function findQuestion(ui, query, label, id) {
    // Сначала исключаем совпадение со старой выдачей во время задержки поиска.
    await ui.row.waitFor()
    await ui.search.fill('Отсутствующая запись')
    await ui.empty.waitFor()
    await ui.search.fill(query)
    await ui.row.getByRole('img', { name: label, exact: true }).waitFor()
    assert.equal(await ui.row.getAttribute('data-record-id'), id)
}

async function reopen(ui, expected) {
    const { row, card, field, answer, correct } = ui
    assert.equal(await row.getAttribute('data-record-id'), expected.id)
    await row.dblclick()
    await card.getByRole('heading', { name: title + ' — Вопрос' }).waitFor()
    assert.equal(await button(card, 'bootstrap').count(), 2)
    assert.equal(await field('Статус').inputValue(), expected.status)
    assert.equal(await field('Баллы').inputValue(), String(expected.default_points))
    assert.equal(await field('Код').inputValue(), expected.code)
    assert.equal(await field('Вопрос').inputValue(), expected.content ?? '')
    for (const [i, item] of expected.data.answers.entries()) {
        assert.equal(await answer(i + 1).inputValue(), item.text)
        assert.equal(await correct(i + 1).isChecked(), item.is_correct)
    }
}

async function activate(ui, sql, expected) {
    const { field, answer, correct, finish, card } = ui
    await field('Вопрос').fill(content)
    await answer(1).fill('Москва')
    await answer(2).fill('  Казань  ')
    await field('Статус').selectOption('active')
    await finish.click()
    await card.getByRole('alert').filter({ hasText: 'Отметьте один правильный ответ' })
        .waitFor()
    assert.equal(await correct(1).getAttribute('aria-invalid'), 'true')
    assert.deepEqual(readQuestion(sql), expected)

    await correct(1).check()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    expected.content = content
    expected.data.answers[0].text = 'Москва'
    expected.data.answers[0].is_correct = true
    expected.data.answers[1].text = '  Казань  '
    expected.status = 'active'
    expected.revision = 3
    assert.deepEqual(readQuestion(sql), expected)
}

async function checkUsage(card, points, withOverride = false) {
    await button(card, 'Используется в тестах').click()
    const count = withOverride ? 2 : 1
    await card.getByText('Количество связанных тестов — ' + count, { exact: true }).waitFor()
    const table = card.getByRole('table', { name: 'Используется в тестах' })
    const cells = [
        'Т01', 'География', 'Столицы', String(points), 'Из вопроса', 'Черновик'
    ]
    if (withOverride) {
        cells.push('Т02', 'История', 'Столицы', '5', 'Из теста', 'Черновик')
    }
    assert.deepEqual(await table.getByRole('cell').allTextContents(), cells)
    await button(card, 'Общие сведения').click()
}

async function checkConcurrentEdit(page, ui, sql, expected) {
    const local = 'Правка во время изменения баллов'
    await ui.answer(2).fill(local)
    const tab = await page.context().newPage()
    try {
        await tab.goto(page.url())
        await openBank(tab)
        const editor = questionUI(tab)
        await reopen(editor, expected)
        await editor.field('Баллы').fill('2,75')
        await editor.save.click()
        await editor.saved.waitFor()
        expected.default_points = 2.75
        expected.revision = 4
        assert.deepEqual(readQuestion(sql), expected)
        await checkUsage(editor.card, expected.default_points)
    } finally {
        await tab.close()
    }

    const conflict = page.getByRole('dialog', {
        name: 'Вопрос был изменён другим пользователем'
    })
    await ui.finish.click()
    await button(conflict, 'Вернуться к редактированию').click()
    assert.equal(await ui.answer(2).inputValue(), local)
    assert.equal(await ui.field('Баллы').inputValue(), '1')
    assert.deepEqual(readQuestion(sql), expected)

    await ui.finish.click()
    await button(conflict, 'Загрузить актуальную версию').click()
    await ui.card.locator('[data-field="default_points"][value="2.75"]').waitFor()
    assert.equal(await ui.answer(2).inputValue(), expected.data.answers[1].text)
    assert.deepEqual(readQuestion(sql), expected)
}

async function checkStatusChanges(page, ui, sql, expected) {
    const { field, save, saved, finish, card, row, search, empty } = ui
    const status = field('Статус')
    const archive = page.getByRole('dialog', { name: 'Архивирование вопроса' })
    await status.selectOption('archive')
    await finish.click()
    await archive.getByText(/используется в 1 тесте\./).waitFor()
    await button(archive, 'Отмена').click()
    await archive.waitFor({ state: 'hidden' })
    assert.equal(await status.inputValue(), 'active')
    assert.deepEqual(readQuestion(sql), expected)

    await status.selectOption('archive')
    await finish.click()
    await archive.getByText(/используется в 1 тесте\./).waitFor()
    // Пока открыт диалог, меняется только состав тестов, редакция вопроса та же.
    addPlacement(sql, true)
    await button(archive, 'Архивировать').click()
    await archive.getByText(/используется в 2 тестах\./).waitFor()
    assert.deepEqual(readQuestion(sql), expected)
    await button(archive, 'Архивировать').click()
    await card.waitFor({ state: 'hidden' })
    expected.status = 'archive'
    expected.revision = 5
    assert.deepEqual(readQuestion(sql), expected)
    await findQuestion(ui, 'Архивный', 'Архивный', expected.id)
    await reopen(ui, expected)
    await status.selectOption('active')
    await save.click()
    await saved.waitFor()
    expected.status = 'active'
    expected.revision = 6
    assert.deepEqual(readQuestion(sql), expected)
    await button(card, 'Закрыть карточку').click()
    await empty.waitFor()
    await search.fill(expected.code)
    await row.getByRole('img', { name: 'Активный' }).waitFor()
    await reopen(ui, expected)

    await status.selectOption('draft')
    await finish.click()
    const draft = page.getByRole('dialog', { name: 'Перевод вопроса в черновик' })
    await draft.getByText(/используется в 2 тестах\./).waitFor()
    await button(draft, 'Перевести в черновик').click()
    await card.waitFor({ state: 'hidden' })
    expected.status = 'draft'
    expected.revision = 7
    assert.deepEqual(readQuestion(sql), expected)
    await row.getByRole('img', { name: 'Черновик' }).waitFor()
    await reopen(ui, expected)
    await checkUsage(card, expected.default_points, true)
}

async function runBrowser(origin, sql) {
    const browser = await firefox.launch()
    try {
        const context = await browser.newContext()
        context.setDefaultTimeout(10000)
        const errors = []
        context.on('weberror', event => errors.push(event.error().message))
        const page = await context.newPage()
        await page.goto(origin)
        await page.getByLabel('Логин', { exact: true }).fill('bootstrap')
        await page.getByLabel('Пароль', { exact: true }).fill('bootstrap-password-123')
        await button(page, 'Войти').click()
        await openBank(page)
        const ui = questionUI(page)
        await ui.empty.waitFor()
        await button(page, 'Новая запись').click()
        const expected = await createDraft(ui, sql)
        await findQuestion(ui, 'Казань', 'Черновик', expected.id)
        await page.reload()
        await openBank(page)
        await reopen(ui, expected)
        console.log('Проверены повторная запись черновика, поиск по ответу и открытие')
        await activate(ui, sql, expected)
        addPlacement(sql)
        await ui.row.getByRole('img', { name: 'Активный' }).waitFor()
        await reopen(ui, expected)
        await checkUsage(ui.card, 1)
        await checkConcurrentEdit(page, ui, sql, expected)
        console.log('Проверены активация, баллы и конфликт редакций в двух вкладках')
        await checkStatusChanges(page, ui, sql, expected)
        console.log('Проверены повторное подтверждение и оба источника баллов')
        assert.deepEqual(errors, [])
    } finally {
        await browser.close()
    }
}

// Ресурсы регистрируются только после создания, снимаются в обратном порядке.
function dispose() {
    while (cleanup.length) {
        try {
            cleanup.pop()()
        } catch (error) {
            process.exitCode = 1
            console.error('Ошибка очистки временного стенда', error)
        }
    }
}

process.once('SIGINT', () => process.exit(130))
process.once('SIGTERM', () => process.exit(143))
process.once('exit', dispose)
try {
    const stand = checkStand()
    const { connection, sql } = postgres(stand.url)
    const origin = await startServices(stand, connection, sql)
    bootstrap(stand.url, sql)
    console.log('Готовы Nginx, Go API и временная БД PostgreSQL 17', database)
    await runBrowser(origin, sql)
} finally {
    dispose()
}
if (!process.exitCode) {
    console.log('PASS Firefox E2E: черновик, активация, архив, восстановление и возврат в черновик')
}
