import assert from 'node:assert/strict'
import { server } from './admin-browser-server.mjs'
import { resolve } from 'node:path'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { build } from '../admin/node_modules/vite/dist/node/index.js'
import {
    history, publishedTest, savedTest, versionDetails, versionPage
} from './test-publication-fixtures.mjs'

// Сборка изолированного RecordDialog. Для входа в карточку не нужны
// справочник, рабочая БД или тестовые маршруты в самом приложении.
async function buildDialog() {
    const root = resolve(import.meta.dirname, '../admin')
    const input = resolve(root, 'src/assignment-dialog-test.jsx')
    const entry = `
        import React from 'react'
        import { createRoot } from 'react-dom/client'
        import RecordDialog from './AdminWorkspace/RecordDialog'
        import { CardSession, useCardSession } from './App/useCardSession'
        import styles from './App/App.module.css'

        function Screen() {
            const [user, setUser] = React.useState({ id: 'admin' })
            const session = useCardSession(user)
            const [editor, setEditor] = React.useState(null)
            window.expire = () => {
                session.onAuthChange({ action: 'check', user: null })
                setUser(null)
                setEditor({ entity: 'test-assignments', id: null })
            }
            if (!user) {
                const login = () => setUser({ id: 'admin' })
                return <button onClick={login}>Войти</button>
            }
            function open(event) {
                const id = location.hash.slice(1) || null
                setEditor({
                    entity: 'test-assignments', id, origin: event.currentTarget
                })
            }
            const model = {
                editor, close: () => setEditor(null),
                refreshLists: entity => window.saved.push(entity)
            }
            return (
                <CardSession.Provider value={session.cardSession}>
                    <div className={styles.root}>
                        <button onClick={open}>Открыть</button>
                        <RecordDialog currentUserId="admin" model={model} />
                    </div>
                </CardSession.Provider>
            )
        }
        window.saved = []
        createRoot(document.getElementById('root')).render(<Screen />)
    `
    const result = await build({
        root, configFile: false, logLevel: 'error',
        plugins: [{
            name: 'assignment-dialog-test',
            resolveId: id => id === input ? id : null,
            load: id => id === input ? entry : null
        }],
        build: { write: false, rollupOptions: { input } }
    })
    const script = result.output.find(asset => asset.isEntry)
    const style = result.output.find(asset => asset.fileName.endsWith('.css'))
    return { script: script.code, style: style.source }
}

const base = '/api/admin/test-assignments'
const employee = {
    id: crypto.randomUUID(), fullname: 'Петров Пётр', login: 'petrov'
}
const test = publishedTest(savedTest(), 3)
const versions = history(test)
const latest = versions[0]
const option = {
    test_id: test.id, name: test.name, code: 'Т-1',
    published_version: latest.version, test_version_id: latest.id,
    published_at: latest.published_at, published_by_login: 'Автор'
}
const now = '2026-12-31T10:00:00Z'
const due = '2027-02-03T10:30:00Z'
const empty = { available_from: null, due_at: null, time_limit_seconds: null }
const oldName = 'Проверка знаний в 2025 году'

function record(fields = {}) {
    return {
        id: crypto.randomUUID(), revision: 1,
        collaborator_id: employee.id, collaborator_fullname: employee.fullname,
        test_id: test.id, test_version_id: latest.id, test_name: test.name,
        version: 3, status: 'assigned', source_type: 'manual',
        creation_method: 'manual', creation_operation_id: crypto.randomUUID(),
        previous_assignment_id: null, assigned_by: null, assigned_by_login: null,
        assigned_at: now, created_at: now, updated_at: now, server_time: now,
        ...empty, started_at: null, finished_at: null, expires_at: null,
        last_activity_at: null, next_attempt_at: null, effective_due_at: null,
        attempts_started: 0, attempts_limit: 3, attempts_remaining: 3,
        availability: 'available', can_start: true, can_continue: false,
        can_start_next_attempt: false, ...fields
    }
}

function journal() {
    const items = Array.from({ length: 51 }, () => ({
        operation_id: crypto.randomUUID(), action: 'update', created_at: now,
        actor_login: 'admin', before: empty, after: { ...empty, due_at: due },
        previous_assignment_id: null, reason: null
    }))
    Object.assign(items[0], { action: 'cancel', reason: 'Перевод', after: null })
    Object.assign(items[50], { action: 'bulk_create', before: null })
    return items
}

function button(page, name) {
    return page.getByRole('button', { name, exact: true })
}

function dialog(page, name) {
    return page.getByRole('dialog', { name, exact: true })
}

function field(page, name) {
    return page.getByLabel(name, { exact: true })
}

async function focused(control) {
    await control.waitFor()
    assert.ok(await control.evaluate(el => el === document.activeElement),
        'Ожидался фокус на ' + control)
}

function sendPage(route, items, offset, limit) {
    const page = items.slice(offset, offset + limit)
    return route.fulfill({ json: { items: page, total: items.length } })
}

async function serve(route, state) {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const offset = Number(searchParams.get('offset'))
    const limit = Number(searchParams.get('limit'))
    const path = '/api/admin/tests/' + test.id + '/versions'
    if (request.method() !== 'GET') {
        const body = request.postDataJSON()
        const key = request.headers()['idempotency-key']
        const method = request.method()
        state.writes.push({ pathname, method, key, body })
        const send = state.responses.shift()
        if (send) {
            return send(route, body)
        }
    } else if (pathname === '/api/admin/collaborators') {
        state.filters.push(searchParams.get('status'))
        return sendPage(route, [employee], offset, limit)
    } else if (pathname === base + '/test-options') {
        state.queries.push(searchParams.get('q'))
        return sendPage(route, [option], offset, limit)
    } else if (pathname === path) {
        const json = versionPage(test, versions, offset, limit)
        return route.fulfill({ json })
    } else if (pathname.startsWith(path + '/')) {
        const row = versions.find(row => pathname === path + '/' + row.version)
        const json = versionDetails(test, row)
        if (!row.is_latest) json.name = oldName
        return route.fulfill({ json })
    } else if (pathname.endsWith('/history')) {
        state.pages.push(offset)
        return sendPage(route, state.history, offset, limit)
    } else {
        const json = state.cards.get(pathname)
        if (json) {
            return route.fulfill({ json })
        }
    }
    state.errors.push(request.method() + ' ' + pathname)
    return route.fulfill({ status: 404 })
}

function succeed(state, item, status = 200) {
    state.cards.set(base + '/' + item.id, item)
    const json = {
        assignment_id: item.id, revision: item.revision,
        operation_id: status === 201 ? item.creation_operation_id : crypto.randomUUID()
    }
    state.responses.push(route => route.fulfill({ status, json }))
}

async function prepare(browser, assets, touch = false) {
    const state = {
        errors: [], filters: [], queries: [], pages: [], history: journal(),
        writes: [], responses: [], cards: new Map()
    }
    const viewport = touch ? { width: 390, height: 844 } : { width: 1280, height: 800 }
    const page = await browser.newPage({
        locale: 'ru-RU', timezoneId: 'Europe/Moscow', viewport, hasTouch: touch
    })
    page.on('pageerror', error => state.errors.push(error.message))
    page.setDefaultTimeout(6000)
    await page.route('http://localhost/**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/') {
            const body = '<!doctype html><html lang="ru"><meta charset="utf-8">' +
                '<meta name="viewport" content="width=device-width">' +
                '<link rel="stylesheet" href="/test.css"><div id="root"></div>' +
                '<script type="module" src="/test.js"></script></html>'
            return route.fulfill({ contentType: 'text/html', body })
        }
        if (path === '/test.js') {
            return route.fulfill({ contentType: 'text/javascript', body: assets.script })
        }
        if (path === '/test.css') {
            return route.fulfill({ contentType: 'text/css', body: assets.style })
        }
        return serve(route, state)
    })
    await page.goto('http://localhost/')
    return { page, state }
}

async function guarded(page) {
    return page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
    })
}

async function create(page, state) {
    await button(page, 'Открыть').click()
    const card = dialog(page, 'Новое назначение теста')
    await button(card, 'Сохранить').click()
    await page.getByText('Выберите сотрудника').waitFor()
    const person = button(card, 'Выбрать сотрудника')
    await focused(person)
    await person.press('Enter')
    const picker = dialog(page, 'Выбор объекта')
    await picker.getByText(employee.fullname).waitFor()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await focused(person)
    assert.ok(await guarded(page))
    assert.deepEqual(state.filters, ['active'])
    await button(card, 'Выбрать тест').click()
    await field(picker, 'Поиск: Тест').fill('Т-1')
    await picker.getByText('Т-1').waitFor()
    await page.keyboard.press('Enter')
    await card.getByText(/Версия 3 · .*Автор/).waitFor()
    assert.ok(state.queries.includes('Т-1'))
    await button(card, 'Выбрать опубликованную версию').click()
    await picker.getByRole('row').filter({ hasText: /^2/ }).waitFor()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await card.getByText(/Выбрана предыдущая версия 2/).waitFor()
    await card.getByText(oldName, { exact: true }).waitFor()
    const start = field(card, 'Доступен с')
    const end = field(card, 'Срок окончания')
    await start.fill('2027-01-10T10:00')
    await end.fill('2027-02-03T13:30')
    await field(card, 'Индивидуальный лимит времени, с').fill('120')
    const save = button(card, 'Сохранить')
    await save.click()
    await dialog(page, 'Назначить предыдущую версию?').waitFor()
    await page.keyboard.press('Escape')
    await focused(save)
    assert.equal(state.writes.length, 0)
    const period = {
        available_from: '2027-01-10T07:00:00.000Z',
        due_at: '2027-02-03T10:30:00.000Z', time_limit_seconds: 120
    }
    const item = record({
        ...period, version: 2, test_version_id: versions[1].id, test_name: oldName
    })
    succeed(state, item, 201)
    await save.click()
    await button(page, 'Назначить').click()
    await page.getByText('Назначение сохранено').waitFor()
    const [post] = state.writes
    assert.equal(post.method, 'POST')
    assert.equal(post.pathname, base)
    assert.deepEqual(post.body, {
        ...period, test_id: test.id, collaborator_id: employee.id,
        test_version_id: versions[1].id, expected_published_version: 3
    })
    assert.equal(await button(page, 'Выбрать тест').count(), 0)
    assert.equal(await guarded(page), false)
    return item
}

async function edit(page, state, item) {
    const end = field(page, 'Срок окончания')
    await end.fill('2027-01-01T13:30')
    await button(page, 'Прохождение').click()
    await page.getByText('Доступен', { exact: true }).waitFor()
    await button(page, 'Сохранить и закрыть').click()
    await page.getByText(/Окончание должно быть/).waitFor()
    await focused(end)
    await end.fill('2027-03-01T13:30')
    await page.keyboard.press('Escape')
    const close = dialog(page, 'Внимание')
    await close.waitFor()
    await page.keyboard.press('Escape')
    await focused(end)
    await button(page, 'Закрыть карточку').click()
    state.responses.push(route => route.fulfill({ status: 409, json: {
        error: 'test_assignment_revision_conflict', field: 'revision',
        message: 'Состояние назначения изменилось'
    } }))
    await button(close, 'Да').click()
    await page.getByText('Состояние назначения изменилось').waitFor()
    assert.equal(await end.inputValue(), '2027-03-01T13:30')
    const reload = button(page, 'Загрузить актуальную карточку')
    await reload.click()
    await page.keyboard.press('Escape')
    await focused(reload)
    const refreshed = { ...item, revision: 2 }
    state.cards.set(base + '/' + item.id, refreshed)
    await reload.click()
    await button(page, 'Загрузить').click()
    await page.getByText('Загружена актуальная карточка').waitFor()
    assert.equal(await end.inputValue(), '2027-02-03T13:30')
    await end.fill('')
    succeed(state, { ...refreshed, due_at: null, revision: 3 })
    await button(page, 'Сохранить и закрыть').click()
    await focused(button(page, 'Открыть'))
    const put = state.writes.at(-1)
    assert.equal(put.method, 'PUT')
    assert.equal(put.body.revision, 2)
    assert.equal(put.body.due_at, null)
    assert.equal(put.pathname, base + '/' + item.id)
}

async function manage(page, state) {
    const active = record({
        status: 'in_progress', availability: 'in_progress', attempts_started: 1,
        attempts_remaining: 2, can_start: false, can_continue: true,
        due_at: due, effective_due_at: due, started_at: now
    })
    state.cards.set(base + '/' + active.id, active)
    await page.goto('http://localhost/#' + active.id)
    await button(page, 'Открыть').click()
    await button(page, 'Прохождение').click()
    await page.getByText('Выполняется').waitFor()
    assert.equal(await button(page, 'Сохранить').count(), 0)
    await button(page, 'История изменений').click()
    await page.getByText('Перевод').waitFor()
    await page.getByText('Прежние параметры').first().waitFor()
    await page.locator('article').nth(49).scrollIntoViewIfNeeded()
    await page.getByText('Массовое назначение').waitFor()
    assert.deepEqual(state.pages, [0, 50])
    await button(page, 'Общие сведения').click()
    const extend = button(page, 'Продлить')
    await extend.click()
    const prompt = dialog(page, 'Продление назначения')
    await button(prompt, 'Отмена').click()
    await focused(extend)
    await extend.click()
    await button(prompt, 'Продлить').click()
    const end = field(prompt, 'Новый срок окончания')
    await prompt.getByText('Укажите срок позже текущего').waitFor()
    await focused(end)
    await end.fill('2027-03-02T13:00')
    const next = '2027-03-02T10:00:00.000Z'
    const extended = { ...active, due_at: next, effective_due_at: next, revision: 2 }
    succeed(state, extended)
    await button(prompt, 'Продлить').click()
    await page.getByText('Назначение сохранено').waitFor()
    await focused(extend)
    assert.deepEqual(state.writes.at(-1).body, { revision: 1, due_at: next })

    const cancel = button(page, 'Отменить назначение')
    await cancel.click()
    const dismiss = dialog(page, 'Отмена назначения')
    await dismiss.waitFor()
    await page.keyboard.press('Escape')
    await focused(cancel)
    await cancel.click()
    await button(dismiss, 'Отменить назначение').click()
    await dismiss.getByText('Укажите причину отмены').waitFor()
    const reason = field(dismiss, 'Причина отмены')
    await focused(reason)
    await reason.fill('  Перевод  ')
    const cancelled = {
        ...extended, status: 'cancelled', availability: 'cancelled',
        finished_at: now, revision: 3
    }
    state.responses.push(route => route.abort())
    await button(dismiss, 'Отменить назначение').click()
    const retry = button(page, 'Повторить запрос')
    await retry.waitFor()
    assert.ok(await guarded(page))
    succeed(state, cancelled)
    await retry.click()
    const reassign = button(page, 'Назначить повторно')
    await reassign.waitFor()
    assert.deepEqual(state.writes.at(-1), state.writes.at(-2))
    assert.deepEqual(state.writes.at(-1).body, { reason: 'Перевод', revision: 2 })
    assert.equal(await cancel.count(), 0)
    assert.equal(await extend.count(), 0)
    await reassign.click()
    const repeat = dialog(page, 'Повторное назначение')
    await repeat.getByText(/Версия предыдущего назначения — 3/).waitFor()
    await repeat.getByText(/Версия 3 ·/).waitFor()
    await page.keyboard.press('Escape')
    await focused(reassign)
    await reassign.click()
    const created = record({ previous_assignment_id: active.id })
    succeed(state, created, 201)
    await button(repeat, 'Назначить повторно').click()
    const previous = button(page, active.id)
    await previous.waitFor()
    await focused(button(page, 'Общие сведения'))
    assert.deepEqual(state.writes.at(-1).body, {
        ...empty, revision: 3, test_version_id: latest.id,
        expected_published_version: latest.version
    })
    await previous.press('Enter')
    await reassign.waitFor()
    const forms = await page.locator('form[id]').evaluateAll(nodes => nodes.map(n => n.id))
    assert.equal(new Set(forms).size, 2)
    await page.keyboard.press('Escape')
    await focused(previous)
    await page.keyboard.press('Escape')
    await focused(button(page, 'Открыть'))
}

async function restore(page, state) {
    const item = record()
    state.cards.set(base + '/' + item.id, item)
    await page.goto('http://localhost/#' + item.id)
    await button(page, 'Открыть').click()
    const limit = 'Индивидуальный лимит времени, с'
    await field(page, limit).fill('90')
    await button(page, 'Отменить назначение').click()
    const reason = field(page, 'Причина отмены')
    await reason.fill('Смена программы')
    const before = state.writes.length
    await page.evaluate(() => window.expire())
    await button(page, 'Войти').click()
    const prompt = dialog(page, 'Отмена назначения')
    await prompt.waitFor()
    assert.equal(await reason.inputValue(), 'Смена программы')
    await page.keyboard.press('Escape')
    await prompt.waitFor({ state: 'hidden' })
    assert.equal(await field(page, limit).inputValue(), '90')
    assert.equal(state.writes.length, before)
    await page.keyboard.press('Escape')
    await button(page, 'Нет').click()
    await button(page, 'Открыть').waitFor()
}

async function mobile(page, state) {
    await button(page, 'Открыть').tap()
    const dialogPicker = dialog(page, 'Выбор объекта')
    await button(page, 'Выбрать сотрудника').tap()
    await dialogPicker.getByText(employee.fullname).tap()
    await button(dialogPicker, 'Применить').tap()
    await button(page, 'Выбрать тест').tap()
    await dialogPicker.getByText('Т-1').tap()
    await button(dialogPicker, 'Применить').tap()
    await page.getByText(/Версия 3 ·/).waitFor()
    const card = dialog(page, 'Новое назначение теста')
    assert.ok(await card.evaluate(el => el.clientWidth >= el.scrollWidth))
    state.responses.push(route => route.fulfill({ status: 409, json: {
        error: 'test_assignment_version_conflict',
        field: 'expected_published_version', message: 'Проверьте выбор версии'
    } }))
    await button(card, 'Сохранить').tap()
    await card.getByText('Проверьте выбор версии').waitFor()
    const version = button(card, 'Выбрать опубликованную версию')
    await focused(version)
    await version.tap()
    await dialogPicker.getByText('2', { exact: true }).tap()
    await button(dialogPicker, 'Применить').tap()
    await card.getByText(/Выбрана предыдущая версия 2/).waitFor()
    await button(card, 'Закрыть карточку').tap()
    await button(page, 'Нет').tap()
    await card.waitFor({ state: 'hidden' })
    assert.equal(state.writes.length, 1)
}

// Проверяем точку входа и обновления таблицы в собранном Admin.
async function serveDirectory(route, state) {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const json = data => route.fulfill({ json: data })
    if (pathname === '/api/auth/me') {
        return json({ id: 'admin', login: 'admin', role: 'admin' })
    }
    if (pathname === '/api/admin/health') {
        return json({ status: 'ok', database: 'connected' })
    }
    if (pathname === '/api/admin/questions') {
        return json({ items: [], total: 0 })
    }
    if (pathname === '/api/admin/tests') {
        return json({ items: [{ ...test, status: 'closed' }], total: 1 })
    }
    if (pathname === '/api/admin/collaborators' &&
        searchParams.get('status') === 'active') {
        return json({ items: [state.recipient], total: 1 })
    }
    if (pathname === '/api/admin/collaborators/' + employee.id) {
        if (request.method() === 'PUT') {
            const { lastname } = request.postDataJSON()
            const fullname = lastname + ' Пётр'
            Object.assign(state.person, { lastname, fullname })
            state.item.collaborator_fullname = fullname
            return json({ id: employee.id })
        }
        return json(state.person)
    }
    if (pathname === base && request.method() === 'GET') {
        const query = Object.fromEntries(searchParams)
        state.requests.push(query)
        const items = [...state.cards.values()].filter(row =>
            (!query.status || query.status === row.status) &&
            (!query.due_to || row.due_at && Date.parse(row.due_at) <=
                Date.parse(query.due_to)))
        return sendPage(route, items, Number(query.offset), Number(query.limit))
    }
    return serve(route, state)
}

async function filterDirectory(page, state) {
    const main = page.getByRole('main')
    const row = main.getByRole('row', { name: employee.fullname })
    const filters = button(main, 'Фильтры')
    await filters.click()
    const panel = main.getByRole('form', { name: 'Фильтры назначений' })
    const apply = button(panel, 'Применить')
    const versions = button(panel, 'Выбрать опубликованную версию')
    assert.ok(await versions.isDisabled())
    await field(panel, 'Статус').selectOption('assigned')
    await field(panel, 'Источник').selectOption('manual')
    assert.equal(await panel.locator('option[value=automatic]').count(), 0)
    const uuid = field(panel, 'UUID операции')
    await uuid.fill('123')
    await apply.click()
    await focused(uuid)
    await panel.getByRole('alert').waitFor()
    await uuid.fill(state.item.creation_operation_id)
    const picker = dialog(page, 'Выбор объекта')
    await button(panel, 'Выбрать сотрудника').click()
    await picker.getByText(employee.fullname).dblclick()
    assert.equal(state.filters.at(-1), null)
    await button(panel, 'Выбрать тест').click()
    await picker.getByText(test.name).dblclick()
    await versions.click()
    await picker.getByRole('row').filter({ hasText: /^3/ }).dblclick()
    await panel.getByText('Версия 3').waitFor()
    await field(panel, 'Доступен с').fill('2026-12-31T10:00')
    await field(panel, 'Срок окончания от').fill('2027-02-01T00:00')
    const end = field(panel, 'Срок окончания до')
    await end.fill('2027-01-01T00:00')
    await apply.click()
    await focused(end)
    assert.equal(state.requests.length, 1)
    await end.fill('2027-02-03T13:30')
    await apply.click()
    await row.waitFor()
    assert.deepEqual(state.requests.at(-1), {
        status: 'assigned', source_type: 'manual', collaborator_id: employee.id,
        test_id: test.id, test_version_id: latest.id,
        operation_id: state.item.creation_operation_id,
        available_from: '2026-12-31T07:00:00.000Z',
        due_from: '2027-01-31T21:00:00.000Z',
        due_to: '2027-02-03T10:30:00.000Z', limit: '50', offset: '0'
    })
    assert.equal(await filters.textContent(), 'Фильтры (9)')
    await button(panel, 'Очистить тест').click()
    assert.ok(await versions.isDisabled())
    assert.equal(await panel.getByText('Версия 3').count(), 0)
    await filters.click()
    await row.click()
    await row.press('Enter')
    const card = dialog(page, test.name + ' — Назначение теста')
    await field(card, 'Срок окончания').fill('2027-02-04T13:30')
    const updated = { ...state.item, due_at: '2027-02-04T10:30:00Z', revision: 2 }
    succeed(state, updated)
    await button(card, 'Сохранить и закрыть').click()
    await main.getByText('Записей не найдено.').waitFor()
    assert.deepEqual(state.requests.at(-1), state.requests[1])
    await page.waitForFunction(() => document.activeElement.textContent
        .includes('Новая запись') && document.activeElement.tagName === 'BUTTON')
    assert.equal(await main.locator('[aria-selected=true]').count(), 0)
    await filters.click()
    await panel.getByText('Версия 3').waitFor()
    await button(panel, 'Сбросить').click()
    await row.getByText(/04.02.2027.*13:30:00/).waitFor()
    assert.deepEqual(state.requests.at(-1), { limit: '50', offset: '0' })
    await filters.click()
    state.item = updated
}

async function directoryActions(page, state) {
    const main = page.getByRole('main')
    const row = main.getByRole('row', { name: employee.fullname })
    const card = dialog(page, test.name + ' — Назначение теста')
    await row.dblclick()
    await button(card, employee.fullname).press('Enter')
    const person = dialog(page, employee.fullname + ' — Сотрудник')
    await field(person, 'Фамилия').fill('Орлов')
    await button(person, 'Сохранить и закрыть').click()
    await person.waitFor({ state: 'hidden' })
    await page.keyboard.press('Escape')
    const renamed = main.getByRole('row', { name: 'Орлов Пётр' })
    await renamed.waitFor()
    await focused(renamed)
    assert.equal(await renamed.getAttribute('aria-selected'), 'true')

    const bulk = button(main, 'Массовое назначение')
    const picker = dialog(page, 'Выбор объекта')
    await bulk.click()
    const start = dialog(page, 'Массовое назначение')
    await button(start, 'Выбрать тест').click()
    await picker.getByText('Т-1').dblclick()
    await start.getByText(/Версия 3 · .*Автор/).waitFor()
    await page.keyboard.press('Escape')
    await focused(bulk)
    assert.equal(state.writes.length, 1)

    const create = button(main, 'Новая запись')
    await create.click()
    const draft = dialog(page, 'Новое назначение теста')
    await button(draft, 'Выбрать сотрудника').click()
    await picker.getByText(state.recipient.fullname).dblclick()
    await button(draft, 'Выбрать тест').click()
    await picker.getByText('Т-1').dblclick()
    const created = record({
        collaborator_id: state.recipient.id,
        collaborator_fullname: state.recipient.fullname
    })
    succeed(state, created, 201)
    await button(draft, 'Сохранить и закрыть').click()
    await main.getByRole('row', { name: state.recipient.fullname }).waitFor()
    await focused(create)
    assert.equal(state.writes.at(-1).method, 'POST')
    assert.equal(state.writes.at(-1).body.collaborator_id, state.recipient.id)
    assert.equal(await main.locator('tbody tr').count(), 2)
}

async function checkDirectory(browser, touch) {
    const viewport = touch ? { width: 375, height: 812 } : { width: 1440, height: 840 }
    const page = await browser.newPage({
        locale: 'ru-RU', timezoneId: 'Europe/Moscow', viewport, hasTouch: touch
    })
    const item = record({ available_from: now, due_at: due })
    const state = {
        item, errors: [], requests: [], filters: [], queries: [],
        cards: new Map([[base + '/' + item.id, item]]),
        writes: [], responses: [],
        recipient: {
            id: crypto.randomUUID(), login: 'sidorov', fullname: 'Сидоров Олег'
        },
        person: {
            ...employee, lastname: 'Петров', firstname: 'Пётр',
            is_dismiss: false, updated_at: now, account: null
        }
    }
    page.setDefaultTimeout(7000)
    page.on('pageerror', error => state.errors.push(error.message))
    await page.route('**/api/**', route => serveDirectory(route, state))
    try {
        await page.goto('http://127.0.0.1:' + server.address().port)
        await button(page, 'Тестирование').click()
        await button(page, 'Назначения').click()
        const main = page.getByRole('main')
        const row = main.getByRole('row', { name: employee.fullname })
        await row.waitFor()
        assert.deepEqual(await main.getByRole('columnheader').allTextContents(), [
            'Сотрудник', 'Тест', 'Версия', 'Статус', 'Доступен с',
            'Срок окончания', 'Попытки', 'Источник', 'Дата назначения'
        ])
        const cells = await row.getByRole('cell').allTextContents()
        assert.deepEqual(cells.slice(0, 4), [employee.fullname, test.name, '3', 'Назначен'])
        assert.match(cells[4], /31.12.2026.*13:00:00/)
        assert.match(cells[5], /03.02.2027.*13:30:00/)
        assert.deepEqual(cells.slice(6, 8), ['0 из 3', 'Вручную'])
        assert.equal(cells[8], cells[4])
        await row.getByRole('img', { name: 'Назначен' }).waitFor()
        if (touch) {
            const cell = await row.locator('td').first().boundingBox()
            assert.ok(cell.width >= 160)
            await button(main, 'Фильтры').tap()
            const panel = main.getByRole('form')
            assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth))
            assert.ok(await page.evaluate(() =>
                document.documentElement.scrollWidth <= innerWidth))
            const apply = button(panel, 'Применить')
            const bounds = await panel.boundingBox()
            const action = await apply.boundingBox()
            assert.ok(action.y + action.height <= bounds.y + bounds.height)
            await field(panel, 'Статус').selectOption('completed')
            await apply.tap()
            await main.getByText('Записей не найдено.').waitFor()
            await button(panel, 'Сбросить').tap()
            await row.waitFor()
            await button(main, 'Фильтры').tap()
            await row.locator('td').first().tap()
            const open = button(main, 'Открыть выбранную запись')
            await open.tap()
            const card = dialog(page, test.name + ' — Назначение теста')
            await button(card, 'Закрыть карточку').tap()
            await focused(open)
        } else {
            await filterDirectory(page, state)
            await directoryActions(page, state)
        }
        assert.deepEqual(state.errors, [])
    } catch (error) {
        console.error(state.errors, await page.locator('body').innerText())
        throw error
    } finally {
        await page.close()
    }
}

const assets = await buildDialog()
const browser = await firefox.launch()
try {
    for (const touch of [false, true]) {
        const { page, state } = await prepare(browser, assets, touch)
        try {
            if (touch) {
                await mobile(page, state)
            } else {
                const item = await create(page, state)
                await edit(page, state, item)
                await manage(page, state)
                await restore(page, state)
                const saved = await page.evaluate(() => window.saved)
                assert.deepEqual(saved, Array(6).fill('test-assignments'))
            }
            assert.deepEqual(state.errors, [])
            assert.equal(state.responses.length, 0)
        } catch (error) {
            const text = await page.locator('body').innerText()
            console.error(state.errors, text.slice(0, 2000))
            throw error
        } finally {
            await page.close()
        }
    }
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
    await checkDirectory(browser, false)
    await checkDirectory(browser, true)
    console.log('Справочник и карточка назначения — проверки Firefox пройдены')
} finally {
    server.close()
    await browser.close()
}
