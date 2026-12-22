import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { newTest, newTestSection } from '../admin/src/Tests/helpers.js'
import { server } from './admin-browser-server.mjs'

const owner = crypto.randomUUID()
const published = '2026-12-22T11:00:00Z'
const publishedLabel = 'Версия 4 от 22.12.2026'
const title = 'Охрана труда'
const pages = [
    'Общие сведения', 'Отображение', 'Разделы', 'Основной',
    'Структура теста', 'Шкалы', 'Описание'
]

function fixture() {
    const { createKey, ...fields } = newTest()
    const safety = newTestSection('Безопасность')
    safety.sort_order = 2
    safety.items.push({
        id: crypto.randomUUID(), question_id: crypto.randomUUID(), sort_order: 1,
        is_required: true, points: 2.5, data: { schema_version: 1 },
        question_title: 'Инструктаж', question_type: 'multiple_choice',
        question_code: null, question_status: 'active', question_revision: 10,
        default_points: 1, effective_points: 2.5, points_source: 'test'
    })
    return {
        ...fields, id: crypto.randomUUID(), name: title, status: 'closed',
        code: 'ОТ', revision: 12, passing_percent: 0, time_limit_seconds: 61,
        sections: [...fields.sections, safety], sections_count: 2,
        questions_count: 1, selected_questions_count: 1,
        published_version: 4, published_at: published,
        created_at: published, updated_at: published,
        created_by: 'author', updated_by: 'editor',
        has_unpublished_changes: true, has_changed_questions: false,
        changed_questions_count: 0, has_archived_questions: false,
        can_publish: false
    }
}

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

function field(card, name) {
    return card.getByRole('textbox', { name, exact: true })
}

function row(page, name) {
    return page.getByRole('row', { name, exact: true })
}

function unauthorized(route) {
    return route.fulfill({ status: 401, json: { error: 'unauthorized' } })
}

async function openAdmin(browser, options) {
    const config = { timezoneId: 'Europe/Moscow', ...options }
    const page = await browser.newPage(config)
    page.setDefaultTimeout(7000)
    const errors = []
    const record = fixture()
    const records = new Map([[record.id, record]])
    const writes = []
    const reads = []
    const user = { id: owner, login: 'admin', role: 'admin' }
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => {
        const request = route.request()
        const { pathname } = new URL(request.url())
        const method = request.method()
        if (pathname === '/api/auth/me' || pathname === '/api/auth/login') {
            return route.fulfill({ json: user })
        }
        if (pathname === '/api/auth/logout') {
            return route.fulfill({ status: 204 })
        }
        if (pathname === '/api/admin/accounts/by-login') {
            return route.fulfill({ json: { ...user, login: 'author' } })
        }
        const emptyLists = ['/api/admin/collaborators', '/api/admin/questions']
        if (emptyLists.includes(pathname)) {
            return route.fulfill({ json: { items: [], total: 0 } })
        }
        const list = pathname === '/api/admin/tests'
        if (list && method === 'GET') {
            const items = [...records.values()]
            return route.fulfill({ json: { items, total: items.length } })
        }
        const id = list ? crypto.randomUUID() : pathname.split('/').at(-1)
        const previous = records.get(id)
        if (!list && !previous) {
            errors.push(pathname)
            return route.fulfill({ status: 404 })
        }
        if (method === 'GET') {
            reads.push(id)
            return route.fulfill({ json: previous })
        }
        const body = request.postDataJSON()
        const key = request.headers()['idempotency-key']
        writes.push({ method, body, key })
        if (previous && body.revision !== previous.revision) {
            const json = { error: 'test_revision_conflict' }
            return route.fulfill({ status: 409, json })
        }
        const base = previous ?? {
            ...fixture(), id, published_version: null, published_at: null,
            questions_count: 0, selected_questions_count: 0, created_by: 'admin'
        }
        const revision = (previous?.revision ?? body.sections.length) + 1
        const json = {
            ...base, ...structuredClone(body), revision,
            sections_count: body.sections.length,
            updated_by: 'admin'
        }
        for (const section of json.sections) {
            section.items = section.items.map(item => {
                const items = previous.sections.flatMap(row => row.items)
                return { ...items.find(row => row.id === item.id), ...item }
            })
        }
        records.set(id, json)
        return route.fulfill({ status: list ? 201 : 200, json })
    })
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    await row(page, title).waitFor()
    const card = page.locator('dialog[open]').first()
    return { page, card, user, record, writes, reads, errors }
}

async function checkGuard(page, dirty) {
    const prevented = await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
    })
    assert.equal(prevented, dirty)
}

async function checkError(card, name, message) {
    const input = field(card, name)
    const alert = card.locator('header').getByRole('alert')
    await alert.filter({ hasText: message }).waitFor()
    assert.equal(await input.getAttribute('aria-invalid'), 'true')
    assert.equal(await input.getAttribute('aria-describedby'),
        await alert.getAttribute('id'))
    assert.ok(await input.evaluate(node => node === document.activeElement))
    const general = button(card, 'Общие сведения')
    assert.equal(await general.getAttribute('aria-current'), 'page')
}

async function checkCreate(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    const headers = await page.getByRole('columnheader').allTextContents()
    assert.deepEqual(headers, [
        'Название', 'Код', 'Статус', 'Разделов', 'Вопросов', 'К выдаче',
        'Проходной балл (%)', 'Последняя публикация'
    ])
    const cells = await row(page, title).locator('td').allTextContents()
    assert.deepEqual(cells, [
        title, 'ОТ', 'Закрытый', '2', '1', '1', '0', publishedLabel
    ])
    await button(page, 'Новая запись').click()
    await card.getByRole('heading', { name: 'Новый тест' }).waitFor()
    await card.getByText('Не публиковался').waitFor()
    const nav = card.getByRole('navigation', { name: 'Разделы карточки' })
    assert.deepEqual(await nav.getByRole('button').allTextContents(), pages)
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const add = button(card, '+ Новый раздел')
    const status = card.getByRole('combobox', { name: 'Статус' })
    const access = card.getByRole('checkbox', {
        name: 'Открытый тест (самостоятельное назначение)'
    })
    assert.equal(await status.inputValue(), 'draft')
    assert.deepEqual(await status.locator('option').allTextContents(), [
        'Черновик', 'Активный', 'Закрытый', 'Архивный'
    ])
    assert.equal(await access.isChecked(), false)
    const id = await card.locator('form').getAttribute('id')
    assert.ok(id)
    for (const label of pages) {
        const tab = button(nav, label)
        await tab.click()
        assert.equal(await tab.getAttribute('aria-current'), 'page')
        assert.equal(await save.getAttribute('form'), id)
        for (const control of [save, finish, add]) {
            assert.ok(await control.isVisible())
            assert.ok(await control.isEnabled())
        }
    }
    await checkGuard(page, false)
    await finish.click()
    await checkError(card, 'Название', /Заполните название/)
    await field(card, 'Название').fill('  ')
    await save.click()
    await checkError(card, 'Название', /Заполните название/)
    await field(card, 'Код').fill('01 / A')
    await field(card, 'Название').fill('Контроль знаний')
    await status.selectOption('active')
    await access.check()
    await checkGuard(page, true)
    for (const [label, invalid, valid, message] of [
        ['Проходной балл (%)', '100,01', '0', /от 0 до 100/],
        ['Длительность (мин.)', '0,01', '1,5', /целых секунд/],
        ['Срок прохождения (дн.)', '3.5', '12', /целое число/],
        ['Срок действия результата (дн.)', '0', '365', /целое число/]
    ]) {
        await field(card, label).fill(invalid)
        await button(nav, 'Описание').click()
        await save.click()
        await checkError(card, label, message)
        await field(card, label).fill(valid)
    }
    assert.equal(writes.length, 0)
    await button(nav, 'Шкалы').click()
    await add.click()
    const second = button(nav, 'Новый раздел')
    assert.equal(await second.getAttribute('aria-current'), 'page')
    assert.equal(await second.getAttribute('aria-description'), 'Раздел теста')
    const gate = Promise.withResolvers()
    await page.route('**/api/admin/tests', async route => {
        await gate.promise
        await route.fallback()
    }, { times: 1 })
    const sent = page.waitForRequest(req => req.method() === 'POST')
    await save.click()
    await sent
    try {
        for (const control of [save, finish, add]) {
            assert.ok(await control.isDisabled())
        }
        await page.keyboard.press('Escape')
        await card.locator('form').evaluate(form => form.requestSubmit())
        assert.equal(await page.locator('dialog[open]').count(), 1)
    } finally {
        gate.resolve()
    }
    await card.getByText('Тест сохранён').waitFor()
    await checkGuard(page, false)
    assert.equal(writes.length, 1)
    const [{ method, body, key }] = writes
    assert.equal(method, 'POST')
    assert.match(key, /^[a-f\d-]{36}$/)
    assert.equal(body.name, 'Контроль знаний')
    assert.equal(body.status, 'active')
    assert.equal(body.access_mode, 'open')
    assert.equal(body.passing_percent, 0)
    assert.equal(body.time_limit_seconds, 90)
    assert.equal(body.completion_period_days, 12)
    assert.equal(body.result_validity_days, 365)
    assert.deepEqual(body.sections.map(s => s.name), ['Основной', 'Новый раздел'])
    assert.equal(await second.getAttribute('aria-current'), 'page')
    await button(nav, 'Общие сведения').click()
    assert.equal(await field(card, 'Длительность (мин.)').inputValue(), '1.5')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    const created = row(page, body.name)
    await created.waitFor()
    assert.deepEqual(await created.locator('td').allTextContents(), [
        body.name, '01 / A', 'Активный', '2', '0', '0', '0', 'Не публиковался'
    ])
    await created.dblclick()
    await access.uncheck()
    await status.selectOption('archive')
    await button(card, 'Описание').click()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes[1].method, 'PUT')
    assert.equal(writes[1].body.revision, 3)
    assert.equal(writes[1].body.access_mode, 'assigned')
    assert.equal(writes[1].body.status, 'archive')
    assert.deepEqual(writes[1].body.sections, body.sections)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkEdit(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    const source = row(page, title)
    await source.press('Enter')
    await card.getByText(publishedLabel).waitFor()
    const duration = field(card, 'Длительность (мин.)')
    const name = field(card, 'Название')
    assert.equal(await duration.inputValue(), '1 мин 1 с')
    const metadata = card.getByLabel('Сведения о карточке')
    assert.equal(await metadata.locator('time').count(), 2)
    assert.equal(await button(metadata, 'editor').count(), 1)
    await name.fill('Новое название')
    await button(metadata, 'author').click()
    const account = page.getByRole('dialog', { name: 'author — Администратор' })
    await account.locator('form').waitFor()
    const ids = await page.locator('dialog[open] form').evaluateAll(forms =>
        forms.map(form => form.id)
    )
    assert.equal(ids.length, 2)
    assert.ok(ids[0] && ids[1] && ids[0] !== ids[1])
    await page.keyboard.press('Escape')
    await account.waitFor({ state: 'hidden' })
    await metadata.locator('button:focus').waitFor()
    assert.equal(await name.inputValue(), 'Новое название')
    await button(card, 'Безопасность').click()
    const prompt = page.getByRole('dialog', { name: 'Внимание' })
    await button(card, 'Закрыть карточку').click()
    await prompt.getByText('Сохранить изменения?').waitFor()
    await button(prompt, 'Отмена').click()
    await checkGuard(page, true)

    const problem = { field: 'time_limit_seconds', message: 'Укажите время' }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await page.keyboard.press('Escape')
    await button(prompt, 'Да').click()
    await checkError(card, 'Длительность (мин.)', problem.message)
    assert.equal(await name.inputValue(), 'Новое название')
    await page.keyboard.press('Escape')
    await button(prompt, 'Да').click()
    await card.waitFor({ state: 'hidden' })
    await checkGuard(page, false)
    const updated = row(page, 'Новое название')
    await page.locator('tbody tr:focus').waitFor()
    assert.ok(await updated.evaluate(node => node === document.activeElement))
    assert.equal(writes.length, 1)
    const [{ body }] = writes
    assert.equal(body.time_limit_seconds, 61)
    assert.equal(body.revision, record.revision)
    assert.equal('published_version' in body, false)
    assert.equal('created_by' in body, false)
    const [item] = body.sections[1].items
    assert.equal(item.id, record.sections[1].items[0].id)
    assert.equal(item.points, 2.5)
    assert.equal('question_title' in item, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkConflict(browser) {
    const { page, card, record, reads, writes, errors } = await openAdmin(browser)
    await row(page, title).dblclick()
    const name = field(card, 'Название')
    await name.fill('Мой тест')
    const before = record.revision
    record.revision++
    record.name = 'Правки коллеги'
    const finish = button(card, 'Сохранить и закрыть')
    const reload = button(page, 'Загрузить актуальную версию')
    await finish.click()
    await button(page, 'Вернуться к редактированию').click()
    assert.equal(await name.inputValue(), 'Мой тест')
    assert.deepEqual(reads, [record.id])
    await finish.click()
    await reload.waitFor()
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ json: { ...record, sections: null } }), { times: 1 })
    await reload.click()
    const alert = card.getByRole('alert')
    await alert.filter({ hasText: /прочитать карточку/ }).waitFor()
    assert.equal(await name.inputValue(), 'Мой тест')
    await checkGuard(page, true)
    await finish.click()
    await reload.click()
    await card.getByRole('heading', { name: record.name + ' — Тест' }).waitFor()
    assert.equal(await name.inputValue(), record.name)
    await checkGuard(page, false)
    assert.deepEqual(writes.map(r => r.body.revision), [before, before, before])
    await field(card, 'Код').fill('Новый код')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    await row(page, record.name).getByText('Новый код').waitFor()
    assert.equal(writes[3].body.revision, record.revision)
    assert.deepEqual(errors, [])
    await page.close()
}

async function expire(page) {
    await page.route('**/api/auth/me', unauthorized, { times: 1 })
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await button(page, 'Войти').waitFor()
}

async function signIn(page) {
    await page.getByLabel('Логин', { exact: true }).fill('admin')
    await page.getByLabel('Пароль', { exact: true }).fill('test-password')
    await button(page, 'Войти').click()
    await page.getByRole('navigation', { name: 'Разделы LMS' }).waitFor()
}

async function checkExpiredCreate(browser) {
    const { page, card, reads, writes, errors } = await openAdmin(browser)
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill('Новый черновик')
    await button(card, '+ Новый раздел').click()
    const sent = page.waitForRequest(req => req.method() === 'POST')
    await page.route('**/api/auth/me', unauthorized, { times: 1 })
    await page.route('**/api/admin/tests', unauthorized, { times: 1 })
    await button(card, 'Сохранить и закрыть').click()
    const first = await sent
    await button(page, 'Войти').waitFor()
    await checkGuard(page, true)
    await signIn(page)
    const current = page.locator('aside [aria-current="page"]')
    assert.equal(await current.textContent(), 'Тесты')
    const section = button(card, 'Новый раздел')
    assert.equal(await section.getAttribute('aria-current'), 'page')
    await checkGuard(page, true)
    assert.equal(writes.length, 0)
    assert.equal(reads.length, 0)
    await button(card, 'Общие сведения').click()
    assert.equal(await field(card, 'Название').inputValue(), 'Новый черновик')
    await button(card, 'Сохранить').click()
    await card.getByText('Тест сохранён').waitFor()
    assert.equal(writes.length, 1)
    assert.equal(writes[0].key, first.headers()['idempotency-key'])
    assert.deepEqual(writes[0].body, first.postDataJSON())
    await checkGuard(page, false)
    await expire(page)
    await signIn(page)
    assert.equal(await card.count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkExpiredEdit(browser) {
    const { page, card, reads, record, writes, errors } = await openAdmin(browser)
    await row(page, title).dblclick()
    const name = field(card, 'Название')
    await name.fill('Мои правки')
    await button(card, 'Безопасность').click()
    const revision = record.revision
    record.revision++
    await expire(page)
    await signIn(page)
    const section = button(card, 'Безопасность')
    assert.equal(await section.getAttribute('aria-current'), 'page')
    assert.equal(writes.length, 0)
    await button(card, 'Сохранить').click()
    await button(page, 'Вернуться к редактированию').click()
    assert.deepEqual(reads, [record.id])
    assert.equal(writes[0].body.revision, revision)
    const [item] = writes[0].body.sections[1].items
    assert.equal(item.question_id, record.sections[1].items[0].question_id)
    await button(card, 'Общие сведения').click()
    assert.equal(await name.inputValue(), 'Мои правки')
    await page.keyboard.press('Escape')
    await button(page, 'Нет').click()
    await card.waitFor({ state: 'hidden' })
    await checkGuard(page, false)
    await expire(page)
    await signIn(page)
    assert.equal(await card.count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkOwner(browser) {
    const { page, card, user, writes, errors } = await openAdmin(browser)
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill('Правка первого администратора')
    await expire(page)
    user.id = crypto.randomUUID()
    await signIn(page)
    assert.equal(await card.count(), 0)
    await checkGuard(page, false)
    await expire(page)
    user.id = owner
    await signIn(page)
    assert.equal(await card.count(), 0)
    assert.equal(writes.length, 0)

    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill('До выхода')
    // Имитируем явный выход при открытом модальном окне.
    await page.locator('nav [aria-label="Выйти"]').dispatchEvent('click')
    await signIn(page)
    assert.equal(await card.count(), 0)
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkMobile(browser) {
    const viewport = { width: 360, height: 640 }
    const { page, card, record, errors } = await openAdmin(browser, {
        viewport, hasTouch: true
    })
    await row(page, title).tap()
    await button(page, 'Открыть выбранную запись').tap()
    await field(card, 'Длительность (мин.)').fill('0,01')
    await button(card, 'Структура теста').tap()
    await button(card, 'Сохранить и закрыть').tap()
    await checkError(card, 'Длительность (мин.)', /целых секунд/)
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    const actions = ['Сохранить', 'Сохранить и закрыть', '+ Новый раздел']
    for (const control of actions) {
        const box = await button(card, control).boundingBox()
        assert.ok(box.x >= 0 && box.x + box.width <= viewport.width)
        assert.ok(box.y >= 0 && box.y + box.height <= viewport.height)
    }

    await field(card, 'Длительность (мин.)').fill('0,05')
    const problem = { field: 'sections[1].name', message: 'Проверьте раздел' }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await button(card, 'Сохранить').tap()
    await card.getByText(problem.message).waitFor()
    const section = button(card, 'Безопасность')
    assert.equal(await section.getAttribute('aria-current'), 'page')
    await button(card, 'Закрыть карточку').tap()
    await button(page, 'Нет').tap()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(errors, [])
    await page.close()
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await checkCreate(browser)
    console.log('PASS Firefox: таблица, вкладки, проверка полей, POST и PUT')
    await checkEdit(browser)
    console.log('PASS Firefox: метаданные, точная длительность и защита закрытия')
    await checkConflict(browser)
    console.log('PASS Firefox: отмена, ошибка и разрешение конфликта редакций')
    await checkExpiredCreate(browser)
    await checkExpiredEdit(browser)
    await checkOwner(browser)
    console.log('PASS Firefox: восстановление теста и изоляция черновиков')
    await checkMobile(browser)
    console.log('PASS Firefox: сенсорное управление и переход к ошибке')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
