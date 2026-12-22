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

export function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

async function runBrowser(origin, sql, scenario) {
    const browser = await firefox.launch()
    const errors = []
    async function signIn(login = 'bootstrap', password = 'bootstrap-password-123') {
        const context = await browser.newContext({
            viewport: { width: 1500, height: 900 }
        })
        context.setDefaultTimeout(10000)
        context.on('weberror', event => errors.push(event.error().message))
        const page = await context.newPage()
        await page.goto(origin)
        await page.getByLabel('Логин', { exact: true }).fill(login)
        await page.getByLabel('Пароль', { exact: true }).fill(password)
        await button(page, 'Войти').click()
        await button(page, 'Тестирование').waitFor()
        return page
    }

    try {
        const page = await signIn()
        await scenario({ page, signIn, sql })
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

export async function runAdminE2E(scenario) {
    process.once('SIGINT', () => process.exit(130))
    process.once('SIGTERM', () => process.exit(143))
    process.once('exit', dispose)
    try {
        const stand = checkStand()
        const { connection, sql } = postgres(stand.url)
        const origin = await startServices(stand, connection, sql)
        bootstrap(stand.url, sql)
        console.log('Готовы Nginx, Go API и временная БД PostgreSQL 17', database)
        await runBrowser(origin, sql, scenario)
    } finally {
        dispose()
    }
}
