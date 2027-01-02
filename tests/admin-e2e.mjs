import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { isIPv4 } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'

const root = resolve(import.meta.dirname, '..')
const database = 'llms_admin_' + randomUUID().replaceAll('-', '')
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
        'Нужен отдельный Compose-проект PostgreSQL 17 из README')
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
    const addresses = db.NetworkSettings.Ports['5432/tcp']
    assert.deepEqual(addresses, [{ HostIp: url.hostname, HostPort: url.port }],
        'У тестового PostgreSQL должен быть один порт на 127.0.0.1')
    const data = db.Mounts.find(m => m.Destination === '/var/lib/postgresql/data')
    assert.equal(data?.Type, 'volume')
    assert.ok(!['pgdata', 'corporate-lms_pgdata'].includes(data.Name))
    const [volume] = JSON.parse(docker('volume', 'inspect', data.Name))
    assert.equal(volume.Labels[label], project)
    const network = project + '_default'
    const host = db.NetworkSettings.Networks[network]?.IPAddress
    assert.ok(isIPv4(host), 'Нет адреса db в тестовой сети')
    return { url, host, network, config: db.HostConfig }
}

function postgres(url, databaseName) {
    const connection = {
        PGHOST: url.hostname, PGPORT: url.port, PGSSLMODE: 'disable',
        PGUSER: decodeURIComponent(url.username),
        PGPASSWORD: decodeURIComponent(url.password),
        PGCONNECT_TIMEOUT: '5'
    }
    function sql(input, name = databaseName) {
        const env = { PATH: process.env.PATH, ...connection, PGDATABASE: name }
        return run('psql', ['-XAtqw', '-v', 'ON_ERROR_STOP=1'], {
            input, env, timeout: 30000
        })
    }

    const service = sql(`SELECT current_database(),
        current_setting('server_version_num')::int / 10000, rolcreatedb OR rolsuper
        FROM pg_roles WHERE rolname = current_user`, 'postgres')
    assert.equal(service, 'postgres|17|t')
    sql('CREATE DATABASE ' + databaseName, 'postgres')
    cleanup.push(() => sql('DROP DATABASE ' + databaseName + ' WITH (FORCE)', 'postgres'))
    assert.equal(sql('SELECT current_database()'), databaseName)
    const child = new URL(url)
    child.pathname = '/' + databaseName
    // Удерживаем чтение ответов в PostgreSQL, пока Firefox отменяет
    // выгрузку или отзывает сессию. Завершение psql снимает блокировку.
    async function withLockedAnswers(action) {
        const env = { PATH: process.env.PATH, ...connection, PGDATABASE: databaseName }
        const lock = spawn('psql', ['-XAtqw', '-v', 'ON_ERROR_STOP=1'], {
            env, stdio: ['pipe', 'pipe', 'inherit'], timeout: 30000
        })
        const closed = once(lock, 'close')
        try {
            lock.stdin.write('BEGIN; LOCK test_assignment_answers IN ACCESS EXCLUSIVE MODE; SELECT 1;\n')
            const ready = await Promise.race([once(lock.stdout, 'data'), closed])
            assert.equal(ready[0]?.toString().trim(), '1', 'Нет блокировки ответов')
            await action()
        } finally {
            lock.stdin.end()
            assert.equal((await closed)[0], 0, 'Ошибка соединения блокировки')
        }
    }
    return { connection, sql, testURL: child.href, withLockedAnswers }
}

function testProcess(name, env) {
    const args = ['test', '-count=1', '-v', '-run', '^' + name + '$', '.']
    const output = run('go', args, {
        cwd: join(root, 'api'),
        env: { ...process.env, ...env }
    })
    assert.ok(output.includes('--- PASS: ' + name + ' '), output)
    return output
}

function bootstrap(url, sql) {
    sql(readFileSync(join(root, 'postgres/schema.sql')))
    const output = testProcess('TestBootstrapProcess', { LMS_BOOTSTRAP_TEST_URL: url })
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

async function startServices(stand, connection, sql, withPortal) {
    const dir = mkdtempSync(join(tmpdir(), 'llms-admin-e2e-'))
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
    let portal
    if (withPortal) {
        // Второй Nginx использует штатный portal.conf и тот же Go API.
        const [admin] = JSON.parse(docker('inspect', nginx))
        const host = admin.NetworkSettings.Networks[stand.network].IPAddress
        assert.ok(isIPv4(host))
        const id = startContainer([
            '--network', stand.network, '--add-host', 'api:' + host,
            '-p', '127.0.0.1::80',
            '-v', join(root, 'portal') + ':/usr/share/nginx/html:ro',
            '-v', join(root, 'nginx/portal.conf') + ':/etc/nginx/conf.d/default.conf:ro'
        ])
        portal = originFor(id, 80)
        assert.equal(await ready(portal), readFileSync(join(root, 'portal/index.html'), 'utf8'))
    }
    const origins = withPortal ? [origin, portal] : [origin]
    const env = {
        ...connection, PGHOST: stand.host, PGPORT: '5432', PGDATABASE: database,
        PGAPPNAME: database, AUTH_ALLOWED_ORIGINS: origins.join(',')
    }
    const server = startContainer([
        '--network', 'container:' + nginx, '--user', '65534:65534',
        '-v', binary + ':/server:ro', '--entrypoint', '/server',
        ...Object.keys(env).flatMap(name => ['-e', name])
    ], env)

    assert.equal(await ready(origin), readFileSync(join(dist, 'index.html'), 'utf8'))
    async function checkAPI() {
        for (const url of [api + '/health', ...origins.map(base => base + '/api/health')]) {
            assert.deepEqual(JSON.parse(await ready(url)), {
                status: 'ok', database: 'connected'
            })
        }
        // Успешный Ping сам по себе не подтверждает, какую базу использует API.
        assert.equal(sql(`SELECT bool_and(datname = current_database())
            FROM pg_stat_activity WHERE application_name = '${database}'`), 't')
    }
    await checkAPI()
    async function restartAPI() {
        docker('restart', server)
        await checkAPI()
    }
    return { origin, portal, restartAPI }
}

export function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

async function runBrowser({ origin, portal, restartAPI }, { sql, testURL, withLockedAnswers }, scenario) {
    const { firefox } = await import('../admin/node_modules/playwright/index.mjs')
    const browser = await firefox.launch()
    const errors = []
    async function loginAt(url, login, password, action) {
        const context = await browser.newContext({
            viewport: { width: 1500, height: 900 }
        })
        context.setDefaultTimeout(10000)
        context.on('weberror', event => errors.push(event.error().message))
        const page = await context.newPage()
        await page.goto(url)
        await page.getByLabel('Логин', { exact: true }).fill(login)
        await page.getByLabel('Пароль', { exact: true }).fill(password)
        await button(page, 'Войти').click()
        await button(page, action).waitFor()
        return page
    }
    function signIn(login = 'bootstrap', password = 'bootstrap-password-123') {
        return loginAt(origin, login, password, 'Тестирование')
    }
    function signInPortal(login, password) {
        return loginAt(portal, login, password, 'Назначить себе тест')
    }
    function startAttempt(owner, { assignment_id, revision }, answer) {
        testProcess('TestAssignmentAttemptProcess', {
            LMS_ASSIGNMENT_TEST_URL: testURL,
            LMS_ASSIGNMENT_ATTEMPT: JSON.stringify({ owner, assignment_id, revision, answer })
        })
    }

    try {
        const page = await signIn()
        await scenario({ page, signIn, signInPortal, sql, startAttempt, restartAPI, withLockedAnswers })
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

async function withPostgres(name, scenario) {
    process.once('SIGINT', () => process.exit(130))
    process.once('SIGTERM', () => process.exit(143))
    process.once('exit', dispose)
    try {
        const stand = checkStand()
        const db = postgres(stand.url, name)
        await scenario(stand, db)
    } finally {
        dispose()
    }
}

export async function runAdminE2E(scenario, { withPortal = false, withHistory = false } = {}) {
    await withPostgres(database, async (stand, db) => {
        if (withHistory) {
            testProcess('TestAnalyticsHistoryProcess', { LMS_ANALYTICS_HISTORY_URL: db.testURL })
        } else {
            bootstrap(db.testURL, db.sql)
        }
        const services = await startServices(stand, db.connection, db.sql, withPortal)
        console.log('Готовы Nginx, Go API и временная БД PostgreSQL 17', database)
        await runBrowser(services, db, scenario)
    })
}

export async function runAnalyticsLoad(scenario) {
    const name = 'llms_load_' + randomUUID().replaceAll('-', '')
    await withPostgres(name, async (stand, db) => {
        db.sql(readFileSync(join(root, 'postgres/schema.sql')))
        await scenario(db.testURL, stand.config)
    })
}
