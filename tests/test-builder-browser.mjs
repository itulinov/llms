import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import {
    getTestQuestions,
    newTest,
    newTestSection
} from '../admin/src/Tests/helpers.js'
import {
    getQuestionTypeLabels,
    newQuestion
} from '../admin/src/Questions/helpers.js'
import { server } from './admin-browser-server.mjs'

const owner = crypto.randomUUID()
const published = '2026-12-22T11:00:00Z'
const publishedLabel = 'Версия 4 от 22.12.2026'
const title = 'Охрана труда'
const pages = [
    'Общие сведения', 'Прохождение', 'Отображение', 'Навигация',
    'Разделы', 'Основной', 'Структура теста', 'Шкалы',
    'Обратная связь', 'Описание', 'Публикации', 'Назначения'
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
        default_max_answer_attempts: 1, max_answer_attempts: null,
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

function questionOptions(count) {
    const types = Object.keys(getQuestionTypeLabels())
    return Array.from({ length: count }, (_, index) => ({
        id: crypto.randomUUID(),
        code: 'К-' + (index + 1),
        title: 'Вопрос ' + (index + 1),
        type: types[index % types.length],
        status: 'active',
        revision: 1,
        default_max_answer_attempts: index + 1,
        default_points: index + 0.125
    }))
}

function withQuestionInfo(item, question) {
    return {
        ...item,
        question_title: question.title,
        question_code: question.code,
        question_type: question.type,
        question_revision: question.revision,
        question_status: question.status,
        default_points: question.default_points,
        default_max_answer_attempts: question.default_max_answer_attempts,
        effective_points: item.points ?? question.default_points,
        points_source: item.points === null ? 'question' : 'test'
    }
}

async function openAdmin(browser, options) {
    const config = { timezoneId: 'Europe/Moscow', ...options }
    const page = await browser.newPage(config)
    page.setDefaultTimeout(7000)
    const errors = []
    const record = fixture()
    const bank = []
    const searches = []
    const records = new Map([[record.id, record]])
    const writes = []
    const reads = []
    const user = { id: owner, login: 'admin', role: 'admin' }
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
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
        if (pathname === '/api/admin/tests/question-options') {
            const q = searchParams.get('q')
            const limit = Number(searchParams.get('limit'))
            const offset = Number(searchParams.get('offset'))
            searches.push({ q, limit, offset })
            const matches = bank.filter(option => option.title.includes(q))
            const items = matches.slice(offset, offset + limit)
            return route.fulfill({ json: { items, total: matches.length } })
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
            questions_count: 0, selected_questions_count: 0,
            updated_by: 'admin'
        }
        const questions = previous ? getTestQuestions(previous) : {}
        for (const option of bank) {
            questions[option.id] = option
        }
        for (const section of json.sections) {
            json.questions_count += section.items.length
            json.selected_questions_count += section.selection_count ??
                section.items.length
            section.items = section.items.map(item => {
                return withQuestionInfo(item, questions[item.question_id])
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
    return { page, card, user, record, writes, reads, errors, bank, searches }
}

async function checkGuard(page, dirty) {
    const prevented = await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
    })
    assert.equal(prevented, dirty)
}

async function checkError(card, name, message, tab = 'Общие сведения') {
    const input = field(card, name)
    const alert = card.locator('header').getByRole('alert')
    await alert.filter({ hasText: message }).waitFor()
    assert.equal(await input.getAttribute('aria-invalid'), 'true')
    assert.equal(await input.getAttribute('aria-describedby'),
        await alert.getAttribute('id'))
    assert.ok(await input.evaluate(node => node === document.activeElement))
    const active = button(card, tab)
    assert.equal(await active.getAttribute('aria-current'), 'page')
}

async function checkThresholdList(browser) {
    const { page, record, errors, reads } = await openAdmin(browser)
    const search = page.getByLabel('Поиск', { exact: true })
    const large = JSON.rawJSON('99999999999999.9999')
    const maximum = '99999999999999,9999 балла'
    const samples = [
        ['В процентах', 'percent', 75, null, '75 %'],
        ['12,5', 'points', null, 12.5, '12,5 балла'],
        ['Без общего порога', 'none', null, null, 'Без общего порога'],
        ['Не задан', 'points', null, null, 'Не задан'],
        ['99999999999999.9999', 'points', null, large, maximum]
    ]
    const queries = []
    await page.route('**/api/admin/tests?*', route => {
        const { searchParams } = new URL(route.request().url())
        const query = searchParams.get('q')
        queries.push([query, searchParams.get('offset')])
        const sample = samples.find(([q]) => q === query)
        if (!sample) {
            return route.fulfill({ json: { items: [], total: 0 } })
        }
        const [name, passing_mode, passing_percent, passing_points] = sample
        const item = {
            id: record.id, name, passing_mode, passing_percent, passing_points
        }
        const body = JSON.stringify({ items: [item], total: 1 })
        return route.fulfill({ contentType: 'application/json', body })
    })
    for (const [query, , , , expected] of samples) {
        await search.fill(query)
        const cell = row(page, query).locator('td').nth(6)
        assert.equal(await cell.textContent(), expected)
        assert.equal(await cell.getAttribute('title'), expected)
        const fits = await cell.evaluate(node => {
            return node.scrollWidth <= node.clientWidth
        })
        assert.ok(fits)
    }
    assert.deepEqual(queries, samples.map(([query]) => [query, '0']))
    assert.deepEqual(reads, [])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkRelatedHistory(browser) {
    const { page, record, card, writes, errors } = await openAdmin(browser)
    const requests = []
    const items = Array.from({ length: 51 }, (_, index) => ({
        id: crypto.randomUUID(), collaborator_fullname: 'Сотрудник ' + (index + 1),
        test_name: title, version: index % 4 + 1, status: 'completed',
        source_type: 'manual', attempts_started: 1, attempts_limit: 3,
        assigned_at: published
    }))
    await page.route('**/api/admin/test-assignments?*', route => {
        const url = new URL(route.request().url())
        const query = Object.fromEntries(url.searchParams)
        requests.push(query)
        const matches = query.q
            ? items.filter(row => row.collaborator_fullname === query.q) : items
        const offset = Number(query.offset)
        return route.fulfill({ json: {
            items: matches.slice(offset, offset + 50), total: matches.length
        } })
    })
    await row(page, title).dblclick()
    await field(card, 'Название').fill('Правки закрытого теста')
    const assign = button(card, 'Назначить')
    assert.ok(await assign.isDisabled())
    await button(card, 'Назначения').click()
    await card.getByText('Назначить можно только активный тест.').waitFor()
    const first = row(card, 'Сотрудник 1')
    await first.waitFor()
    await card.locator('[data-list-scroll]').evaluate(el => {
        el.scrollTop = el.scrollHeight
    })
    await row(card, 'Сотрудник 51').waitFor()
    const initial = { test_id: record.id, limit: '50', offset: '0' }
    assert.deepEqual(requests, [initial, { ...initial, offset: '50' }])
    assert.equal(await first.locator('td').nth(2).textContent(), '1')
    assert.equal(await row(card, 'Сотрудник 2').locator('td').nth(2).textContent(), '2')
    const filters = card.getByRole('region', { name: 'Связанные назначения' })
    await filters.getByLabel('Статус').selectOption('completed')
    await filters.getByLabel('Источник').selectOption('manual')
    const search = filters.getByLabel('Поиск назначений')
    await search.fill('Сотрудник 25')
    await search.press('Enter')
    await row(card, 'Сотрудник 25').waitFor()
    assert.deepEqual(requests.at(-1), {
        ...initial, status: 'completed', source_type: 'manual', q: 'Сотрудник 25'
    })
    assert.equal(await filters.locator('tbody tr').count(), 1)
    await button(card, 'Общие сведения').click()
    assert.equal(await field(card, 'Название').inputValue(), 'Правки закрытого теста')
    assert.deepEqual(writes, [])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkCreate(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    const headers = await page.getByRole('columnheader').allTextContents()
    assert.deepEqual(headers, [
        'Название', 'Код', 'Статус', 'Разделов', 'Вопросов', 'К выдаче',
        'Проходной балл', 'Последняя публикация'
    ])
    const cells = await row(page, title).locator('td').allTextContents()
    assert.deepEqual(cells, [
        title, 'ОТ', 'Закрытый', '2', '1', '1', '0 %', publishedLabel
    ])
    await button(page, 'Новая запись').click()
    await card.getByRole('heading', { name: 'Новый тест' }).waitFor()
    await card.getByText('Не публиковался').waitFor()
    const nav = card.getByRole('navigation', { name: 'Разделы карточки' })
    assert.deepEqual(await nav.getByRole('button').allTextContents(), pages)
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const add = button(card, '+ Новый раздел')
    const preview = button(card, 'Предпросмотр')
    const publish = button(card, 'Опубликовать')
    const controls = [save, finish, add, preview, publish]
    const actions = card.locator('header button:not([aria-label])')
    assert.deepEqual(await actions.allTextContents(), [
        'Сохранить', 'Сохранить и закрыть', '+ Новый раздел',
        'Предпросмотр', 'Опубликовать', 'Назначить'
    ])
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
    for (const [selector, count] of [
        ['[data-field="limit"]', 1], ['[data-field="completion_period_days"]', 1],
        ['[data-field="result_validity_days"]', 1], ['[name="show_result"]', 1],
        ['[name="completion_message"]', 1], ['[name="instructions"]', 2],
        ['[name="show_question_map"]', 2], ['[name="mode"]', 2],
        ['[data-field="time_limit_minutes"]', 2]
    ]) {
        const inputs = card.locator('form ' + selector)
        assert.equal(await inputs.count(), count, selector)
    }
    for (const label of pages) {
        const tab = button(nav, label)
        await tab.press('Enter')
        assert.equal(await tab.getAttribute('aria-current'), 'page')
        assert.equal(await card.locator('form [data-page]:visible').count(), 1)
        assert.equal(await save.getAttribute('form'), id)
        for (const control of controls) {
            assert.ok(await control.isVisible())
            assert.ok(await control.isEnabled())
        }
    }
    const assign = button(card, 'Назначить')
    assert.ok(await assign.isDisabled())
    await card.getByText('Сохраните тест, чтобы назначить его сотрудникам.').waitFor()
    await button(nav, 'Публикации').click()
    const hint = 'Сохраните тест, чтобы увидеть историю публикаций.'
    await card.getByText(hint).waitFor()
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
    assert.ok(await field(card, 'Проходной балл (%)').isHidden())
    await button(nav, 'Шкалы').click()
    await field(card, 'Проходной балл (%)').fill('100,01')
    await button(nav, 'Описание').click()
    await save.click()
    await checkError(card, 'Проходной балл (%)', /от 0 до 100/, 'Шкалы')
    await field(card, 'Проходной балл (%)').fill('0')
    await button(nav, 'Прохождение').click()
    for (const [label, invalid, valid, message] of [
        ['Длительность (мин.)', '0,01', '1,5', /целых секунд/],
        ['Срок прохождения (дн.)', '3.5', '12', /целое число/],
        ['Срок действия результата (дн.)', '0', '365', /целое число/]
    ]) {
        await field(card, label).fill(invalid)
        await button(nav, 'Описание').click()
        await save.click()
        await checkError(card, label, message, 'Прохождение')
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
        for (const control of controls) {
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
    assert.ok(await assign.isDisabled())
    assert.match(await assign.getAttribute('title'), /опубликуйте/)
    assert.equal(body.name, 'Контроль знаний')
    assert.equal(body.status, 'active')
    assert.equal(body.access_mode, 'open')
    assert.equal(body.passing_percent, 0)
    assert.equal(body.time_limit_seconds, 90)
    assert.equal(body.completion_period_days, 12)
    assert.equal(body.result_validity_days, 365)
    assert.deepEqual(body.sections.map(s => s.name), ['Основной', 'Новый раздел'])
    assert.equal(await second.getAttribute('aria-current'), 'page')
    await button(nav, 'Прохождение').click()
    assert.equal(await field(card, 'Длительность (мин.)').inputValue(), '1.5')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    const created = row(page, body.name)
    await created.waitFor()
    assert.deepEqual(await created.locator('td').allTextContents(), [
        body.name, '01 / A', 'Активный', '2', '0', '0', '0 %', 'Не публиковался'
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

async function checkAttempts(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    const name = 'Пересдача'
    const tab = 'Прохождение'
    const attempts = button(card, tab)
    const limit = field(card, 'Количество попыток')
    const repeat = card.getByRole('group', { name: 'Повторное прохождение' })
    const improve = repeat.getByLabel('Разрешить улучшение успешного результата')
    const interval = field(repeat, 'Интервал между попытками')
    const unit = combo(repeat, 'Единица времени')
    const policy = combo(repeat, 'Засчитываемый результат')
    const warning = repeat.getByText(/может ухудшить результат.*отменит зачёт/)
    const reselect = repeat.getByLabel('Заново выбирать случайные вопросы')
    const options = [improve, interval, unit, policy, reselect]
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')

    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill(name)
    await attempts.press('Enter')
    assert.equal(await limit.inputValue(), '1')
    for (const control of options) {
        assert.ok(await control.isDisabled())
    }
    assert.ok(!await improve.isChecked())
    assert.equal(await interval.inputValue(), '0')
    assert.equal(await unit.inputValue(), 'seconds')
    assert.equal(await policy.inputValue(), 'best')
    assert.ok(await reselect.isChecked())
    await limit.press('Tab')
    const duration = field(card, 'Длительность (мин.)')
    assert.ok(await duration.evaluate(node => node.matches(':focus')))
    await limit.fill('0')
    await button(card, 'Навигация').click()
    await finish.click()
    await checkError(card, 'Количество попыток', /целое число/, tab)

    await limit.fill('3')
    for (const control of options) {
        assert.ok(await control.isEnabled())
    }
    await limit.press('Tab')
    assert.ok(await improve.evaluate(node => node.matches(':focus')))
    await page.keyboard.press('Space')
    assert.ok(await warning.isHidden())
    await policy.selectOption('last')
    await warning.waitFor()
    await reselect.uncheck()
    await unit.selectOption('minutes')
    await interval.fill('0,01')
    await button(card, 'Обратная связь').click()
    await field(card, 'Сообщение после завершения').fill('Готово')
    await save.click()
    await checkError(card, 'Интервал между попытками', /целых секунд/, tab)
    await limit.fill('01')
    await save.click()
    await checkError(card, 'Количество попыток', /целых секунд/, tab)
    assert.equal(writes.length, 0)
    await limit.fill('3')
    await interval.fill('1,')
    await interval.press('Escape')
    const prompt = page.getByRole('dialog', { name: 'Внимание' })
    await button(prompt, 'Отмена').press('Enter')
    await prompt.waitFor({ state: 'hidden' })
    assert.ok(await interval.evaluate(node => node.matches(':focus')))
    await expire(page)
    await signIn(page)
    assert.equal(await attempts.getAttribute('aria-current'), 'page')
    assert.equal(await limit.inputValue(), '3')
    assert.equal(await interval.inputValue(), '1,')
    assert.equal(await unit.inputValue(), 'minutes')
    assert.equal(await policy.inputValue(), 'last')
    assert.ok(await improve.isChecked())
    assert.ok(!await reselect.isChecked())
    await interval.fill('1,5')
    await limit.fill('1')
    for (const control of options) {
        assert.ok(await control.isDisabled())
    }
    await button(card, 'Описание').click()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    const expected = {
        limit: 1, allow_after_pass: true, interval_seconds: 90,
        result_policy: 'last', reselect_questions: false
    }
    assert.equal(writes.length, 1)
    assert.deepEqual(writes[0].body.data.attempts, expected)
    assert.equal(writes[0].body.data.completion_message, 'Готово')

    await row(page, name).dblclick()
    await attempts.click()
    await limit.fill('4')
    assert.equal(await interval.inputValue(), '90')
    assert.equal(await unit.inputValue(), 'seconds')
    assert.equal(await policy.inputValue(), 'last')
    assert.ok(await improve.isChecked())
    assert.ok(!await reselect.isChecked())
    await unit.selectOption('days')
    await interval.fill('0.0078125')
    await policy.selectOption('best')
    assert.ok(await warning.isHidden())
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    assert.equal(writes.length, 2)
    assert.deepEqual(writes[1].body.data.attempts, {
        ...expected, limit: 4, interval_seconds: 675, result_policy: 'best'
    })
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkLegacySettings(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    record.data = newTest(1).data
    for (const section of record.sections) {
        section.data = newTestSection(section.name, 1).data
    }
    await row(page, title).dblclick()
    await button(card, 'Прохождение').click()
    const limit = field(card, 'Количество попыток')
    const unit = combo(card, 'Единица времени')
    assert.equal(await limit.inputValue(), '1')
    await limit.fill('2')
    await unit.selectOption('hours')
    await unit.selectOption('seconds')
    await limit.fill('1')
    await checkGuard(page, false)
    await field(card, 'Срок действия результата (дн.)').fill('90')
    await button(card, 'Навигация').click()
    const map = combo(card, 'Показывать карту вопросов')
    assert.equal(await map.inputValue(), '')
    await combo(card, 'Переход между вопросами').selectOption('free')
    await button(card, 'Сохранить').click()
    await card.getByText('Тест сохранён').waitFor()
    const initial = writes[0].body.data
    assert.equal(initial.schema_version, 1)
    assert.equal('attempts' in initial, false)
    assert.equal('show_question_map' in initial.navigation, false)
    await button(card, 'Основной').click()
    await map.selectOption('false')
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const { data, sections } = writes[1].body
    assert.equal(data.schema_version, 2)
    assert.equal(data.navigation.show_question_map, null)
    assert.equal(sections[0].data.schema_version, 2)
    assert.equal(sections[0].data.navigation.show_question_map, false)
    assert.equal(sections[1].data.schema_version, 1)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkDisplay(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    const name = 'Настройки прохождения'
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill(name)
    const attempts = button(card, 'Прохождение')
    const display = button(card, 'Отображение')
    const navigation = button(card, 'Навигация')
    const feedback = button(card, 'Обратная связь')
    await attempts.click()
    await field(card, 'Срок прохождения (дн.)').fill('7')
    const mode = card.getByRole('combobox', { name: 'Переход между вопросами' })
    const policy = value => card.locator('input[type=radio][value=' + value + ']')
    const hint = card.getByText(/Если задан срок прохождения/)
    assert.ok(await policy('hard').isChecked())
    assert.ok(await hint.isHidden())
    await navigation.click()
    assert.equal(await mode.inputValue(), 'sequential')
    await mode.selectOption('free')
    await card.getByLabel('Разрешить возврат к предыдущим вопросам').uncheck()
    await card.getByLabel('Разрешить пропуск вопросов').uncheck()
    await display.click()
    assert.equal(await card.getByRole('checkbox').count(), 4)
    for (const label of [
        'Показывать название раздела',
        'Показывать номер вопроса',
        'Показывать прогресс прохождения',
        'Показывать оставшееся время при наличии ограничения'
    ]) {
        const flag = card.getByRole('checkbox', { name: label })
        assert.ok(await flag.isChecked())
        await flag.uncheck()
    }

    await feedback.click()
    const result = card.getByRole('checkbox', {
        name: 'Показывать результат после завершения'
    })
    const details = card.getByRole('group', { name: 'Состав результата' })
    const flags = await details.getByRole('checkbox').all()
    assert.equal(flags.length, 5)
    assert.ok(await result.isChecked())
    const defaults = [true, true, true, false, false]
    for (const [index, flag] of flags.entries()) {
        assert.ok(await flag.isEnabled())
        assert.equal(await flag.isChecked(), defaults[index])
        await flag.click()
    }
    await result.uncheck()
    assert.ok(await field(card, 'Сообщение после завершения').isEnabled())
    for (const [index, flag] of flags.entries()) {
        assert.ok(await flag.isDisabled())
        assert.equal(await flag.isChecked(), !defaults[index])
    }
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const cases = [['soft', save], ['require_full_time', finish]]
    for (const [value, action] of cases) {
        await attempts.click()
        await policy(value).check()
        assert.ok(await hint.isVisible())
        await feedback.click()
        await action.click()
        await checkError(card, 'Длительность (мин.)',
            /политики времени/, 'Прохождение')
        assert.equal(writes.length, 0)
        assert.ok(await policy(value).isChecked())
    }
    await field(card, 'Длительность (мин.)').fill('1,5')
    await display.click()
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    assert.equal(await display.getAttribute('aria-current'), 'page')
    await checkGuard(page, false)
    assert.equal(writes.length, 1)
    const [{ method, body }] = writes
    assert.equal(method, 'POST')
    assert.equal(body.time_limit_seconds, 90)
    assert.equal(body.data.deadline_policy, 'require_full_time')
    assert.deepEqual(body.data.navigation, {
        mode: 'free', allow_back: false, allow_skip: false,
        show_question_map: null
    })
    assert.deepEqual(body.data.display, {
        show_section_name: false, show_question_number: false,
        show_progress: false, show_timer: false
    })
    assert.deepEqual(body.data.results, {
        show_result: false, show_points: false, show_percent: false,
        show_grade: false, show_correct_answers: true, show_feedback: true
    })
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    await row(page, name).dblclick()
    await attempts.click()
    assert.ok(await policy('require_full_time').isChecked())
    await navigation.click()
    assert.equal(await mode.inputValue(), 'free')
    await feedback.click()
    assert.ok(await flags[4].isDisabled())
    await result.check()
    for (const [index, flag] of flags.entries()) {
        assert.ok(await flag.isEnabled())
        assert.equal(await flag.isChecked(), !defaults[index])
    }
    await checkGuard(page, true)
    await attempts.click()
    const soft = policy('soft')
    await soft.check()
    await button(card, 'Описание').click()
    const problem = {
        field: 'data.deadline_policy', message: 'Проверьте политику времени'
    }
    await page.route('**/api/admin/tests/*', route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await finish.click()
    await card.getByRole('alert').filter({ hasText: problem.message }).waitFor()
    assert.equal(await attempts.getAttribute('aria-current'), 'page')
    assert.ok(await soft.evaluate(node => node === document.activeElement))
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes[1].method, 'PUT')
    assert.deepEqual(writes[1].body.data, {
        ...body.data, deadline_policy: 'soft',
        results: { ...body.data.results, show_result: true }
    })
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkGradingScale(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    const name = 'Процентная шкала'
    const scale = button(card, 'Шкалы')
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const enabled = card.getByRole('checkbox', {
        name: 'Использовать шкалу оценок'
    })
    const required = card.getByRole('checkbox', {
        name: 'Требовать прохождения всех разделов с заданным проходным баллом'
    })
    const table = card.getByRole('table', { name: 'Границы шкалы оценок' })
    const add = button(card, '+ Добавить границу')
    const percent = index => field(table, 'Процент от, граница ' + index)
    const grade = index => field(table, 'Оценка, граница ' + index)
    const remove = index => button(table, 'Удалить границу ' + index)
    const threshold = field(card, 'Проходной балл (%)')

    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill(name)
    await scale.click()
    await threshold.fill('75')
    await button(card, 'Основной').click()
    await combo(card, 'Режим проходного балла').selectOption('percent')
    await threshold.fill('60,01')
    await scale.click()
    assert.ok(!await required.isChecked())
    assert.ok(!await enabled.isChecked())
    assert.ok(await table.isHidden())
    await required.check()
    await enabled.check()
    await button(card, 'Описание').click()
    await finish.click()
    await card.getByText('Добавьте хотя бы одну границу шкалы').waitFor()
    assert.equal(await scale.getAttribute('aria-current'), 'page')
    assert.ok(await add.evaluate(node => node.matches(':focus')))

    await add.click()
    assert.equal(await percent(1).inputValue(), '0')
    assert.ok(await grade(1).evaluate(node => node.matches(':focus')))
    await grade(1).fill('Низкая')
    await percent(1).fill('1')
    await save.click()
    await checkError(card, 'Процент от, граница 1', /равна 0%/, 'Шкалы')
    await percent(1).fill('0,00')
    await add.click()
    assert.ok(await percent(2).evaluate(node => node.matches(':focus')))
    await percent(2).fill('74,999')
    await button(card, 'Общие сведения').click()
    await save.click()
    await checkError(card, 'Процент от, граница 2', /до двух знаков/, 'Шкалы')
    await percent(2).fill('75,25')
    await grade(2).fill('   ')
    await finish.click()
    await checkError(card, 'Оценка, граница 2', /название оценки/, 'Шкалы')
    await grade(2).fill('Хорошо')
    await add.click()
    await percent(3).fill('75.25')
    await grade(3).fill('Отлично')
    await save.click()
    await checkError(card, 'Процент от, граница 3', /возрастать/, 'Шкалы')
    assert.equal(writes.length, 0)
    await percent(3).fill('100')
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    await checkGuard(page, false)
    const [{ method, body }] = writes
    const boundaries = [
        { percent: 0, grade: 'Низкая' },
        { percent: 75.25, grade: 'Хорошо' },
        { percent: 100, grade: 'Отлично' }
    ]
    assert.equal(method, 'POST')
    assert.equal(body.passing_percent, 75)
    assert.equal(body.sections[0].passing_percent, 60.01)
    assert.equal(body.data.require_all_sections, true)
    assert.deepEqual(body.data.grading_scale, { enabled: true, boundaries })

    await enabled.uncheck()
    await threshold.fill('80')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    const updated = writes[1].body
    assert.equal(writes[1].method, 'PUT')
    assert.equal(updated.passing_percent, 80)
    assert.equal(updated.sections[0].passing_percent, 60.01)
    assert.equal(updated.data.require_all_sections, true)
    assert.deepEqual(updated.data.grading_scale, { enabled: false, boundaries })
    await row(page, name).dblclick()
    await scale.click()
    assert.ok(!await enabled.isChecked())
    assert.ok(await required.isChecked())
    await required.uncheck()
    await enabled.check()
    assert.equal(await percent(2).inputValue(), '75.25')
    assert.equal(await grade(2).inputValue(), 'Хорошо')
    await remove(2).click()
    assert.ok(await remove(2).evaluate(node => node.matches(':focus')))
    assert.equal(await percent(2).inputValue(), '100')
    await grade(2).fill('Максимум')
    await button(card, 'Разделы').click()
    const problem = {
        field: 'data.grading_scale.boundaries[1].grade',
        message: 'Проверьте вторую оценку'
    }
    await page.route('**/api/admin/tests/*', route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await finish.click()
    await checkError(card, 'Оценка, граница 2', problem.message, 'Шкалы')
    assert.equal(await grade(2).inputValue(), 'Максимум')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    const final = writes[2].body
    assert.equal(final.passing_percent, 80)
    assert.equal(final.data.require_all_sections, false)
    assert.deepEqual(final.data.grading_scale, {
        enabled: true,
        boundaries: [boundaries[0], { percent: 100, grade: 'Максимум' }]
    })
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkThresholds(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    const [, safety] = record.sections
    record.sections = [safety]
    record.sections_count = 1
    const source = row(page, title)
    await source.dblclick()
    const scale = button(card, 'Шкалы')
    const section = button(card, safety.name)
    const save = button(card, 'Сохранить')
    const mode = combo(card, 'Режим проходного балла')
    const points = field(card, 'Порог в баллах')
    const percent = field(card, 'Проходной балл (%)')
    const required = card.getByRole('checkbox', { name: /Требовать прохождения/ })
    const active = card.locator('[data-page]:visible')
    const exceeds = /превышает минимальную сумму/
    const diagnostic = /Диагностический тест.*«Пройден».*«Не пройден»/
    await scale.click()
    assert.equal(await mode.inputValue(), 'percent')
    assert.deepEqual(await mode.locator('option').allTextContents(), [
        'Без проходного балла', 'В процентах', 'В баллах'
    ])
    await active.getByText(/общего порога \(0 %\)/).waitFor()
    await mode.selectOption('none')
    assert.ok(await percent.isHidden())
    assert.ok(await points.isHidden())
    await active.getByText(diagnostic).waitFor()
    await required.check()
    await active.getByText(diagnostic).waitFor()
    await section.click()
    assert.equal(await mode.inputValue(), 'none')
    await mode.selectOption('points')
    await points.fill('2,50001')
    await scale.click()
    await save.click()
    await checkError(card, 'Порог в баллах', /четырёх знаков/, safety.name)
    await points.fill('2,5001')
    await active.getByText(exceeds).waitFor()
    await button(card, 'Разделы').click()
    const table = card.getByRole('table', { name: 'Разделы теста' })
    await table.getByText(exceeds).waitFor()
    const cells = await table.locator('tbody td').allTextContents()
    assert.deepEqual(cells.slice(6, 8), ['2,5001 балла', '2,5'])
    await section.click()
    await points.fill('0')
    await scale.click()
    await active.getByText(/нужно пройти все разделы с порогом/).waitFor()
    await required.uncheck()
    await active.getByText(/Диагностический тест.*отдельно/).waitFor()
    await required.check()
    await mode.selectOption('points')
    assert.equal(await points.inputValue(), '')
    await active.getByText('Не задан проходной балл теста').waitFor()
    await points.fill('-1')
    await button(card, 'Описание').click()
    await save.click()
    await checkError(card, 'Порог в баллах', /четырёх знаков/, 'Шкалы')
    await points.fill('2,5001')
    await active.getByText(exceeds).waitFor()
    await mode.selectOption('percent')
    assert.equal(await percent.inputValue(), '0')
    await mode.selectOption('points')
    assert.equal(await points.inputValue(), '2,5001')
    await button(card, 'Структура теста').click()
    const test = card.getByRole('group', { name: 'Сводка по тесту' })
    await test.getByText(exceeds).waitFor()
    await test.getByText('2,5001 балла').waitFor()
    await test.getByText('Не готов').waitFor()
    await active.getByText('0 баллов', { exact: true }).waitFor()
    await field(card, 'Баллы').fill('2,5001')
    await test.getByText('Готов', { exact: true }).waitFor()
    assert.ok(await test.getByText(exceeds).isHidden())
    await scale.click()
    await active.getByText(/общего порога.*и пройти все разделы/).waitFor()
    const problem = { field: 'passing_points', message: 'Проверьте порог' }
    await page.route('**/api/admin/tests/*', route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await section.click()
    await save.click()
    await checkError(card, 'Порог в баллах', problem.message, 'Шкалы')
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const [{ body }] = writes
    assert.equal(body.passing_points, 2.5001)
    assert.equal(body.passing_percent, null)
    assert.equal(body.data.require_all_sections, true)
    assert.equal(body.sections[0].passing_points, 0)
    await source.dblclick()
    await scale.click()
    assert.equal(await mode.inputValue(), 'points')
    assert.equal(await points.inputValue(), '2.5001')
    await mode.selectOption('none')
    await section.click()
    assert.equal(await points.inputValue(), '0')
    await mode.selectOption('none')
    await scale.click()
    await active.getByText(diagnostic).waitFor()
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    const final = writes[1].body
    assert.equal(final.data.require_all_sections, true)
    for (const row of [final, final.sections[0]]) {
        assert.equal(row.data.passing_mode, 'none')
        assert.equal(row.passing_percent, null)
        assert.equal(row.passing_points, null)
    }
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkDescription(browser) {
    const { page, card, writes, record, errors } = await openAdmin(browser)
    const source = row(page, title)
    await source.dblclick()
    const description = button(card, 'Описание')
    const feedback = button(card, 'Обратная связь')
    const display = button(card, 'Отображение')
    const save = button(card, 'Сохранить')
    await display.click()
    await card.getByRole('checkbox', { name: 'Показывать прогресс прохождения' })
        .uncheck()
    await description.click()
    const texts = {
        description: '  <b>Текст</b> & описание\n\nВторая строка  ',
        instructions: '\tПрочтите инструкцию.\n\n',
        completion_message: '\nГотово!\nСпасибо за ответы. '
    }
    const content = field(card, 'Описание теста')
    const instructions = field(card, 'Инструкция перед началом прохождения')
    const message = field(card, 'Сообщение после завершения')
    const fields = [
        [content, texts.description],
        [instructions, texts.instructions]
    ]
    assert.equal(await card.locator('textarea:visible').count(), 2)
    for (const [input, text] of fields) {
        assert.equal(await input.inputValue(), '')
        await input.fill(text)
    }
    await feedback.click()
    assert.equal(await card.locator('textarea:visible').count(), 1)
    assert.equal(await message.inputValue(), '')
    await message.fill(texts.completion_message)
    await display.click()
    const completion = {
        field: 'data.completion_message', message: 'Проверьте сообщение'
    }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 400, json: completion }), { times: 1 })
    await save.click()
    await checkError(card, 'Сообщение после завершения',
        completion.message, 'Обратная связь')
    assert.equal(await message.inputValue(), texts.completion_message)
    const problem = {
        field: 'data.instructions', message: 'Проверьте инструкцию'
    }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await save.click()
    await card.getByRole('alert').filter({ hasText: problem.message }).waitFor()
    assert.equal(await description.getAttribute('aria-current'), 'page')
    const focused = await instructions.evaluate(node => node.matches(':focus'))
    assert.ok(focused)
    for (const [input, text] of fields) {
        assert.equal(await input.inputValue(), text)
    }
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    assert.equal(await description.getAttribute('aria-current'), 'page')
    assert.equal(writes.length, 1)
    const [{ method, body }] = writes
    assert.equal(method, 'PUT')
    assert.deepEqual(body.data, {
        ...record.data, ...texts,
        display: { ...record.data.display, show_progress: false }
    })
    await checkGuard(page, false)
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
    await source.dblclick()
    await feedback.click()
    assert.equal(await message.inputValue(), texts.completion_message)
    await description.click()
    for (const [input, text] of fields) {
        assert.equal(await input.inputValue(), text)
    }
    await content.fill('')
    await checkGuard(page, true)
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(writes[1].body.data, { ...body.data, description: '' })
    assert.deepEqual(errors, [])
    await page.close()
}

function combo(card, name) {
    return card.getByRole('combobox', { name, exact: true })
}

async function checkSectionSettings(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    const original = record.sections[1]
    original.items.push({
        ...original.items[0], id: crypto.randomUUID(), sort_order: 2,
        question_id: crypto.randomUUID(), question_title: 'Второй вопрос'
    })
    record.questions_count = 2
    record.selected_questions_count = 2
    const source = row(page, title)
    await source.dblclick()
    const list = button(card, 'Разделы')
    await list.click()
    const table = card.getByRole('table', { name: 'Разделы теста' })
    assert.deepEqual(await table.getByRole('columnheader').allTextContents(), [
        'Порядок', 'Код', 'Название', 'Всего вопросов', 'К выдаче',
        'Обязательных вопросов', 'Проходной балл', 'Баллы к выдаче',
        'Длительность (мин.)', 'Действия'
    ])
    await button(table, 'Открыть раздел «Безопасность»').click()
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const name = field(card, 'Название')
    assert.equal(await name.inputValue(), original.name)
    await name.fill('')
    await list.click()
    await finish.click()
    await checkError(card, 'Название', /название раздела/, 'Без названия')
    await name.fill('  ')
    await save.click()
    await checkError(card, 'Название', /название раздела/, 'Без названия')
    const label = 'Практика'
    await name.fill(label)
    await field(card, 'Код').fill('П-2')
    const instructions = field(card, 'Инструкция перед началом раздела')
    const text = '  Прочитайте условия.\n\nВторая строка  '
    await instructions.fill(text)
    const selection = combo(card, 'Выбор вопросов')
    const order = combo(card, 'Порядок вопросов')
    const countLabel = 'Количество выдаваемых вопросов'
    const count = field(card, countLabel)
    assert.equal(await selection.inputValue(), 'all')
    assert.ok(await count.isHidden())
    await selection.selectOption('random')
    assert.equal(await order.inputValue(), 'sequential')
    await combo(card, 'Режим проходного балла').selectOption('percent')
    for (const [key, invalid, valid, message] of [
        [countLabel, '', '2', /количество выдаваемых/],
        [countLabel, '1.1', '2', /целое число/],
        ['Проходной балл (%)', '-1', '0', /от 0 до 100/],
        ['Длительность (мин.)', '0,01', '1,5', /целых секунд/]
    ]) {
        await field(card, key).fill(invalid)
        await button(card, 'Описание').click()
        await save.click()
        await checkError(card, key, message, label)
        await field(card, key).fill(valid)
    }
    assert.equal(writes.length, 0)
    await count.fill('1')
    const active = card.locator('[data-page]:visible')
    const excess = 'Обязательных вопросов больше размера выборки'
    await active.getByText(excess).waitFor()
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    const section = writes[0].body.sections[1]
    assert.equal(section.id, original.id)
    assert.equal(section.name, label)
    assert.equal(section.code, 'П-2')
    assert.equal(section.passing_percent, 0)
    assert.equal(section.time_limit_seconds, 90)
    assert.equal(section.data.instructions, text)
    assert.equal(section.selection_mode, 'random')
    assert.equal(section.selection_count, 1)
    assert.equal(section.order_mode, 'sequential')

    await count.fill('2')
    const summary = 'Всего вопросов — 2. К выдаче — 2. Обязательных — 2.'
    await active.getByText(summary).waitFor()
    assert.ok(await active.getByText(/больше размера/).isHidden())
    await count.fill('3')
    const warning = 'Размер выборки превышает число вопросов'
    await active.getByText(warning).waitFor()
    await list.click()
    const practice = table.getByRole('row').filter({ hasText: label })
    const cells = await practice.locator('td').allTextContents()
    assert.deepEqual(cells.slice(0, 9), [
        '2', 'П-2', label + warning, '2', '3', '2', '0 %', '—', '1.5'
    ])
    assert.ok(await button(practice, 'Переместить ниже').isDisabled())
    await button(practice, 'Переместить выше').click()
    assert.ok(await button(practice, 'Переместить выше').isDisabled())
    const menu = card.getByRole('navigation')
    const tabs = await menu.getByRole('button').allTextContents()
    const start = tabs.indexOf('Разделы') + 1
    assert.deepEqual(tabs.slice(start, start + 2), [label, 'Основной'])
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(writes[1].body.sections[0], {
        ...section, sort_order: 1, selection_count: 3
    })

    await source.dblclick()
    await button(card, label).click()
    assert.equal(await instructions.inputValue(), text)
    assert.equal(await count.inputValue(), '3')
    await order.selectOption('random')
    await selection.selectOption('all')
    assert.ok(await count.isHidden())
    assert.ok(await active.getByText(warning).isHidden())
    assert.equal(await order.inputValue(), 'random')
    await save.click()
    await card.getByText('Тест сохранён').waitFor()
    assert.deepEqual(writes[2].body.sections[0], {
        ...section, sort_order: 1, order_mode: 'random',
        selection_mode: 'all', selection_count: null
    })
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkSectionRemoval(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    await row(page, title).dblclick()
    const list = button(card, 'Разделы')
    await list.click()
    const table = card.getByRole('table')
    const safety = table.getByRole('row').filter({ hasText: 'Безопасность' })
    const remove = button(safety, 'Удалить')
    await remove.click()
    const prompt = page.getByRole('dialog', { name: /Удалить раздел/ })
    const warning = /размещения раздела \(1\).*останутся в банке/
    await prompt.getByText(warning).waitFor()
    await page.keyboard.press('Escape')
    await prompt.waitFor({ state: 'hidden' })
    assert.ok(await remove.evaluate(node => node === document.activeElement))
    await checkGuard(page, false)
    await button(card, '+ Новый раздел').click()
    assert.equal(await field(card, 'Название').inputValue(), 'Новый раздел')
    await list.click()
    const extra = table.getByRole('row').filter({ hasText: 'Новый раздел' })
    await button(extra, 'Удалить').click()
    await prompt.getByText('Раздел не содержит вопросов.').waitFor()
    await button(prompt, 'Отмена').click()
    await button(extra, 'Удалить').click()
    await button(prompt, 'Удалить').click()
    await extra.waitFor({ state: 'hidden' })
    await checkGuard(page, false)
    await remove.click()
    await button(prompt, 'Удалить').click()
    await safety.waitFor({ state: 'hidden' })
    assert.equal(await button(card, 'Безопасность').count(), 0)
    for (const label of ['Переместить выше', 'Переместить ниже', 'Удалить']) {
        assert.ok(await button(table, label).isDisabled())
    }
    assert.equal(writes.length, 0)
    await checkGuard(page, true)
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    assert.deepEqual(writes[0].body.sections, [record.sections[0]])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkSectionNavigation(browser) {
    const { page, card, writes, errors } = await openAdmin(browser)
    await button(page, 'Новая запись').click()
    const title = 'Навигация по разделам'
    await field(card, 'Название').fill(title)
    const navigation = button(card, 'Навигация')
    await navigation.click()
    const map = combo(card, 'Показывать карту вопросов')
    assert.equal(await map.inputValue(), '')
    const chosen = map.locator('option:checked')
    assert.equal(await chosen.textContent(), 'Автоматически')
    await button(card, '+ Новый раздел').click()
    const name = 'Второй'
    await field(card, 'Название').fill(name)
    const active = card.locator('[data-page]:visible')
    const mode = combo(card, 'Переход между вопросами')
    const back = combo(card, 'Возврат к предыдущим вопросам')
    const skip = combo(card, 'Пропуск вопросов')
    for (const control of [mode, back, skip, map]) {
        assert.equal(await control.inputValue(), '')
    }
    assert.equal(await chosen.textContent(), 'Наследовать')
    const inherited = 'Переход по порядку. Возврат разрешён. Пропуск разрешён.'
    await active.getByText(inherited).waitFor()
    await active.getByText(/Карта вопросов скрыта/).waitFor()
    await mode.selectOption('free')
    await active.getByText(/Карта вопросов видна/).waitFor()
    await mode.selectOption('')
    await back.selectOption('false')
    await skip.selectOption('true')
    await navigation.click()
    await mode.selectOption('free')
    await map.selectOption('false')
    await card.getByRole('checkbox', { name: 'Разрешить пропуск вопросов' })
        .uncheck()
    await button(card, name).click()
    const custom = 'Переход свободный. Возврат запрещён. Пропуск разрешён.'
    await active.getByText(custom).waitFor()
    await active.getByText(/Карта вопросов скрыта/).waitFor()
    await map.selectOption('true')
    await active.getByText(/Карта вопросов видна/).waitFor()
    const finish = button(card, 'Сохранить и закрыть')
    const problem = {
        field: 'sections[1].data.navigation.show_question_map',
        message: 'Проверьте карту раздела'
    }
    await page.route('**/api/admin/tests', route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await navigation.click()
    await finish.click()
    await card.getByRole('alert').filter({ hasText: problem.message }).waitFor()
    assert.equal(await button(card, name).getAttribute('aria-current'), 'page')
    assert.ok(await map.evaluate(node => node.matches(':focus')))
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes[0].body.data.navigation.show_question_map, false)
    const [main, second] = writes[0].body.sections
    assert.deepEqual(main.data.navigation, {
        mode: null, allow_back: null, allow_skip: null, show_question_map: null
    })
    assert.deepEqual(second.data.navigation, {
        mode: null, allow_back: false, allow_skip: true, show_question_map: true
    })
    await row(page, title).dblclick()
    await button(card, 'Основной').click()
    const defaults = 'Переход свободный. Возврат разрешён. Пропуск запрещён.'
    await active.getByText(defaults).waitFor()
    await active.getByText(/Карта вопросов скрыта/).waitFor()
    await button(card, name).click()
    assert.equal(await map.inputValue(), 'true')
    assert.equal(await back.inputValue(), 'false')
    assert.equal(await skip.inputValue(), 'true')
    await mode.selectOption('sequential')
    await active.getByText(/Карта вопросов видна/).waitFor()
    await map.selectOption('')
    await active.getByText(/Карта вопросов скрыта/).waitFor()
    await back.selectOption('')
    await skip.selectOption('')
    await navigation.click()
    await map.selectOption('true')
    await button(card, name).click()
    await active.getByText(/Карта вопросов видна/).waitFor()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes[1].body.data.navigation.show_question_map, true)
    assert.deepEqual(writes[1].body.sections[1].data.navigation, {
        mode: 'sequential', allow_back: null, allow_skip: null,
        show_question_map: null
    })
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
    await button(card, 'Прохождение').click()
    assert.equal(await duration.inputValue(), '1 мин 1 с')
    await button(card, 'Общие сведения').click()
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
    await checkError(card, 'Длительность (мин.)', problem.message, 'Прохождение')
    await button(card, 'Общие сведения').click()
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

async function checkCreateRetry(browser) {
    const { page, card, bank, writes, errors } = await openAdmin(browser)
    const [option] = questionOptions(1)
    bank.push(option)
    await button(page, 'Новая запись').click()
    const name = 'Повторное создание'
    await field(card, 'Название').fill(name)
    await button(card, 'Структура теста').click()
    const main = group(card, 'Основной')
    await button(main, '+ Добавить вопросы').click()
    const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
    await choice(picker, option).check()
    await button(picker, 'Добавить').click()
    await field(placement(main, option), 'Баллы').fill('3,125')

    let first
    await page.route('**/api/admin/tests', route => {
        const request = route.request()
        const key = request.headers()['idempotency-key']
        first = { method: request.method(), body: request.postDataJSON(), key }
        return route.abort('connectionreset')
    }, { times: 1 })
    const finish = button(card, 'Сохранить и закрыть')
    await finish.click()
    await card.getByRole('alert').filter({ hasText: /связаться с сервером/ }).waitFor()
    await checkGuard(page, true)
    assert.equal(first.method, 'POST')
    assert.match(first.key, /^[a-f\d-]{36}$/)
    assert.equal(first.body.sections[0].items[0].points, 3.125)
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(writes, [first])
    await row(page, name).waitFor()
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

function choice(picker, option, role = 'checkbox') {
    return picker.getByRole(role, { name: option.title, exact: true })
}

function group(card, name) {
    return card.getByRole('region', { name, exact: true })
}

function placement(group, option) {
    const link = button(group.page(), option.title)
    return group.getByRole('row').filter({ has: link })
}

async function checkPicker(browser) {
    const viewport = { width: 1500, height: 900 }
    const session = await openAdmin(browser, { viewport })
    const { page, card, bank, searches, writes, errors } = session
    const name = 'Все типы вопросов'
    bank.push(...questionOptions(54))
    bank[53].title = 'Крайний + & новый'
    bank[6].status = 'draft'
    bank[7].status = 'archive'
    const selected = [...bank.slice(0, 5), bank[53]]
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill(name)
    await button(card, 'Структура теста').click()
    const main = group(card, 'Основной')
    const add = button(main, '+ Добавить вопросы')
    const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
    const search = field(picker, 'Поиск вопросов')
    const apply = button(picker, 'Добавить')
    await main.getByText('В разделе пока нет вопросов.').waitFor()
    await add.click()
    assert.ok(await search.evaluate(node => node.matches(':focus')))
    assert.ok(await apply.isDisabled())
    await choice(picker, bank[0]).waitFor()
    assert.equal(await choice(picker, bank[6]).count(), 0)
    assert.equal(await choice(picker, bank[7]).count(), 0)
    assert.equal(await choice(picker, bank[53]).count(), 0)
    for (const option of selected.slice(0, 5)) {
        await choice(picker, option).check()
    }
    await choice(picker, bank[49]).scrollIntoViewIfNeeded()
    await choice(picker, bank[53]).check()
    assert.deepEqual(searches, [
        { q: '', limit: 50, offset: 0 },
        { q: '', limit: 50, offset: 50 }
    ])
    await search.fill(bank[53].title)
    await picker.getByRole('checkbox').first().waitFor()
    assert.equal(await picker.getByRole('checkbox').count(), 1)
    assert.ok(await choice(picker, bank[53]).isChecked())
    assert.deepEqual(searches.at(-1), {
        q: bank[53].title, limit: 50, offset: 0
    })
    await search.press('Enter')
    assert.equal(writes.length, 0)
    await search.fill('нет совпадений')
    await picker.getByText('Нет доступных вопросов').waitFor()
    await search.fill('')
    assert.ok(await choice(picker, bank[0]).isChecked())
    await picker.getByText('Выбрано — 6').waitFor()
    await apply.click()
    await picker.waitFor({ state: 'hidden' })
    assert.ok(await add.evaluate(node => node.matches(':focus')))
    const headers = await main.getByRole('columnheader').allTextContents()
    assert.deepEqual(headers, [
        'Порядок', 'Код', 'Заголовок', 'Тип вопроса', 'Баллы',
        'Источник баллов', 'Попытки ответа', 'Обязательный', 'Статус', 'Действия'
    ])
    const labels = Object.values(getQuestionTypeLabels())
    for (const [index, option] of selected.entries()) {
        const cells = placement(main, option).locator('td')
        const text = await cells.allTextContents()
        assert.deepEqual(text.slice(0, 4), [
            String(index + 1), option.code, option.title, labels[index]
        ])
        assert.equal(text[8], 'Активный')
    }
    const [first] = selected
    const json = {
        ...newQuestion(), ...first, answers_count: 0, tests_count: 0,
        created_at: published, updated_at: published,
        created_by: null, updated_by: null
    }
    await page.route('**/api/admin/questions/' + first.id, route =>
        route.fulfill({ json }))
    const link = button(main, first.title)
    await link.click()
    const nested = page.getByRole('dialog', { name: first.title + ' — Вопрос' })
    assert.equal(await field(nested, 'Заголовок').inputValue(), first.title)
    await page.keyboard.press('Escape')
    await nested.waitFor({ state: 'hidden' })
    assert.ok(await link.evaluate(node => node.matches(':focus')))
    await button(card, '+ Новый раздел').click()
    await button(card, 'Структура теста').click()
    const extra = group(card, 'Новый раздел')
    const more = button(extra, '+ Добавить вопросы')
    await more.click()
    await choice(picker, bank[5]).waitFor()
    assert.equal(await choice(picker, bank[0]).count(), 0)
    await search.fill(bank[53].title)
    await picker.getByText('Нет доступных вопросов').waitFor()
    await page.keyboard.press('Escape')
    await picker.waitFor({ state: 'hidden' })
    assert.ok(await more.evaluate(node => node.matches(':focus')))
    assert.equal(writes.length, 0)
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const [{ method, body }] = writes
    assert.equal(method, 'POST')
    const items = body.sections[0].items
    assert.deepEqual(items.map(item => item.question_id), selected.map(q => q.id))
    assert.ok(items.every(item => item.points === null && !item.is_required))
    assert.equal(new Set(items.map(item => item.id)).size, selected.length)
    assert.deepEqual(body.sections[1].items, [])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkPlacements(browser) {
    const viewport = { width: 1500, height: 900 }
    const session = await openAdmin(browser, { viewport })
    const { page, card, bank, record, writes, errors } = session
    const [original] = Object.values(getTestQuestions(record))
    const [a, b, c, d] = questionOptions(4)
    delete c.default_max_answer_attempts
    bank.push(original, a, b, c, d)
    await row(page, title).dblclick()
    const structure = button(card, 'Структура теста')
    const main = group(card, 'Основной')
    const safety = group(card, 'Безопасность')
    await structure.click()
    const add = button(main, '+ Добавить вопросы')
    const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
    await page.route('**/api/admin/tests/question-options?*', route =>
        route.fulfill({ status: 500, json: {} }), { times: 1 })
    await add.click()
    await picker.getByRole('alert').waitFor()
    await button(picker, 'Повторить').click()
    await choice(picker, a).waitFor()
    assert.equal(await choice(picker, original).count(), 0)
    for (const option of [a, b, c]) {
        await choice(picker, option).check()
    }
    await button(picker, 'Добавить').click()
    const first = placement(main, a)
    const second = placement(main, b)
    const third = placement(main, c)
    const required = scope => scope.getByRole('checkbox', {
        name: 'Обязательный'
    })
    const points = scope => field(scope, 'Баллы')
    const attempts = scope => field(scope, 'Количество попыток ответа')
    const revert = scope => button(scope, 'Вернуть попытки из вопроса')
    const inherited = async (scope, value) => {
        const source = scope.locator('[data-label="Источник баллов"]')
        await source.getByText('Из вопроса').waitFor()
        assert.equal(await points(scope).inputValue(), String(value))
        await points(scope).focus()
        const hint = await points(scope).getAttribute('placeholder')
        assert.equal(hint, String(value))
        await points(scope).blur()
        assert.equal(await points(scope).inputValue(), String(value))
    }
    await inherited(first, a.default_points)
    await third.getByText('Лимит банка неизвестен').waitFor()
    assert.equal(await attempts(third).inputValue(), '—')
    await attempts(third).fill('4')
    await third.getByText('Вернуть лимит из банка').waitFor()
    await revert(third).click()
    await third.getByText('Лимит банка неизвестен').waitFor()
    assert.equal(await attempts(second).inputValue(), '2')
    assert.ok(await revert(second).isHidden())
    await attempts(second).fill('0')
    await button(card, 'Шкалы').click()
    await button(card, 'Сохранить').click()
    await card.getByRole('alert').filter({ hasText: /целое число/ }).waitFor()
    assert.equal(await structure.getAttribute('aria-current'), 'page')
    assert.ok(await attempts(second).evaluate(node => node.matches(':focus')))
    await attempts(second).fill('6')
    await attempts(placement(safety, original)).fill('7')
    await second.getByText('Вернуть 2 из банка').waitFor()
    await points(second).fill('0')
    await button(card, 'Описание').click()
    await button(card, 'Сохранить и закрыть').click()
    await card.getByRole('alert').filter({ hasText: /четырёх знаков/ }).waitFor()
    assert.equal(await structure.getAttribute('aria-current'), 'page')
    assert.ok(await points(second).evaluate(node => node.matches(':focus')))
    await points(second).fill('7,4321')
    await required(second).check()
    const source = second.locator('[data-label="Источник баллов"]')
    await source.getByText('Из теста').waitFor()
    assert.ok(await button(first, 'Переместить выше').isDisabled())
    assert.ok(await button(third, 'Переместить ниже').isDisabled())
    await button(second, 'Переместить выше').click()
    assert.equal(await second.locator('td').first().innerText(), '1')
    await button(second, 'Переместить ниже').click()
    await combo(third, 'Перенести в раздел').selectOption(record.sections[1].id)
    assert.ok(await button(safety, c.title).evaluate(n => n.matches(':focus')))
    await button(placement(safety, c), 'Удалить').click()
    assert.equal(await button(card, c.title).count(), 0)
    assert.equal(writes.length, 0)
    const save = button(card, 'Сохранить')
    const saved = card.getByText('Тест сохранён')
    await save.click()
    await saved.waitFor()
    const [one, two] = writes[0].body.sections
    const [left, right] = one.items
    const [last] = two.items
    assert.equal(last.id, record.sections[1].items[0].id)
    assert.equal(last.points, 2.5)
    assert.equal(last.max_answer_attempts, 7)
    assert.equal(left.max_answer_attempts, null)
    assert.equal(right.max_answer_attempts, 6)
    assert.equal(left.question_id, a.id)
    assert.equal(right.question_id, b.id)
    assert.equal(right.points, 7.4321)
    assert.equal(right.is_required, true)

    async function replace(scope, from, to, action) {
        const dialog = page.getByRole('dialog', { name: 'Замена вопроса' })
        await button(placement(scope, from), 'Заменить').click()
        await choice(dialog, to, 'radio').check()
        assert.equal(await choice(dialog, from, 'radio').count(), 0)
        await button(dialog, action).click()
        await button(scope, to.title).waitFor()
    }
    await replace(safety, original, a, 'Обменять')
    await replace(main, b, original, 'Обменять')
    assert.equal(writes.length, 1)
    assert.ok(await required(placement(main, original)).isChecked())
    assert.equal(await points(placement(safety, a)).inputValue(), '2.5')
    original.default_points = 9
    original.default_max_answer_attempts = 8
    original.revision++
    b.default_points = 10
    b.default_max_answer_attempts = 9
    b.revision++
    await save.click()
    await saved.waitFor()
    await card.getByRole('status').filter({
        hasText: /Изменились вопросы.*Вопрос 2.*Инструктаж/
    }).waitFor()
    const swapped = writes[1].body.sections.flatMap(section => section.items)
    assert.deepEqual(swapped, [
        { ...left, question_id: b.id },
        { ...right, question_id: original.id },
        { ...last, question_id: a.id }
    ])
    await inherited(second, 10)
    assert.equal(await attempts(second).inputValue(), '9')
    const custom = placement(main, original)
    assert.equal(await attempts(custom).inputValue(), '6')
    await custom.getByText('Вернуть 8 из банка').waitFor()
    await revert(custom).click()
    assert.equal(await attempts(custom).inputValue(), '8')
    assert.equal(await points(custom).inputValue(), '7.4321')
    await button(custom, 'Вернуть баллы из вопроса').click()
    await inherited(custom, 9)
    await replace(safety, a, d, 'Заменить')
    const moved = placement(safety, d)
    assert.equal(await attempts(moved).inputValue(), '7')
    await moved.getByText('Вернуть 4 из банка').waitFor()
    assert.ok(await required(moved).isChecked())
    assert.equal(await points(moved).inputValue(), '2.5')
    await combo(moved, 'Перенести в раздел').selectOption(one.id)
    await button(placement(main, d), 'Переместить выше').click()
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 3)
    const [final, empty] = writes[2].body.sections
    assert.deepEqual(empty.items, [])
    assert.deepEqual(final.items, [
        swapped[0],
        { ...last, question_id: d.id, sort_order: 2 },
        { ...swapped[1], points: null, max_answer_attempts: null, sort_order: 3 }
    ])
    await row(page, title).dblclick()
    await structure.click()
    await inherited(custom, 9)
    assert.equal(await attempts(custom).inputValue(), '8')
    assert.equal(await attempts(placement(main, d)).inputValue(), '7')
    assert.equal(await points(placement(main, d)).inputValue(), '2.5')
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkSummary(browser) {
    const { page, card, bank, record, writes, errors } = await openAdmin(browser)
    const [a, b, c] = questionOptions(3)
    bank.push(a, b, c)
    record.has_changed_questions = true
    record.changed_questions_count = 1
    await row(page, title).dblclick()
    await card.getByText(/неопубликованные изменения/).waitFor()
    await button(card, 'Основной').click()
    await combo(card, 'Режим проходного балла').selectOption('percent')
    await field(card, 'Проходной балл (%)').fill('85')
    await field(card, 'Длительность (мин.)').fill('1,5')
    await combo(card, 'Выбор вопросов').selectOption('random')
    await field(card, 'Количество выдаваемых вопросов').fill('2')
    const structure = button(card, 'Структура теста')
    await structure.click()
    const main = group(card, 'Основной')
    const publication = group(card, 'Сведения о публикации')
    await publication.getByText(publishedLabel).waitFor()
    await publication.getByText(/изменившихся после публикации — 1/).waitFor()
    const test = card.getByRole('group', { name: 'Сводка по тесту' })
    const section = main.getByRole('group', { name: 'Сводка по разделу' })
    const metrics = scope => scope.locator('dl div').evaluateAll(rows => {
        return Object.fromEntries(rows.map(row =>
            [row.firstElementChild.textContent, row.lastElementChild.textContent]
        ))
    })
    await section.getByText(/Размер выборки превышает/).waitFor()
    assert.equal((await metrics(test))['Баллы к выдаче'], '—')
    assert.equal((await metrics(test))['Пустых разделов'], '1')
    await button(main, '+ Добавить вопросы').click()
    const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
    for (const option of bank) {
        await choice(picker, option).check()
    }
    await button(picker, 'Добавить').click()
    const required = option => placement(main, option).getByRole('checkbox')
    await required(b).check()
    await field(placement(main, c), 'Баллы').fill('3,0001')
    assert.deepEqual(await metrics(section), {
        'Всего вопросов': '3', 'К выдаче': '2', 'Обязательных': '1',
        'Неактивных': '0', 'Всего баллов': '4,2501',
        'Баллы к выдаче': '1,25–4,1251', 'Проходной балл': '85 %',
        'Длительность': '1,5 мин'
    })
    assert.deepEqual(await metrics(test), {
        'Разделов': '2', 'Пустых разделов': '0', 'Всего вопросов': '4',
        'К выдаче': '3', 'Обязательных': '2', 'Неактивных': '0',
        'Всего баллов': '6,7501', 'Баллы к выдаче': '3,75–6,6251',
        'Проходной балл': '0 %', 'Предварительная готовность': 'Готов'
    })
    await publication.getByText(/пока не готова/).waitFor()
    await required(a).check()
    assert.equal((await metrics(test))['Баллы к выдаче'], '3,75')
    await required(c).check()
    await section.getByText(/Обязательных вопросов больше/).waitFor()
    assert.equal((await metrics(test))['Баллы к выдаче'], '—')
    await button(placement(main, b), 'Удалить').click()
    assert.equal((await metrics(test))['Баллы к выдаче'], '5,6251')
    assert.equal((await metrics(test))['Всего вопросов'], '3')
    assert.equal(writes.length, 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function mockQuestion(page, question, record) {
    const requests = []
    const json = {
        ...newQuestion(), ...question, answers_count: 0,
        tests_count: record ? 1 : 0, created_at: published,
        updated_at: published, created_by: null, updated_by: null
    }
    await page.route('**/api/admin/questions/' + question.id, route => {
        const request = route.request()
        requests.push(request.method())
        if (request.method() === 'PUT') {
            const body = request.postDataJSON()
            Object.assign(json, body, { revision: body.revision + 1 })
            const limit = body.data.settings.max_attempts ?? 1
            json.default_max_answer_attempts = limit
            Object.assign(question, json)
            if (record) {
                const safety = record.sections[1]
                safety.items[0] = withQuestionInfo(safety.items[0], json)
                record.has_archived_questions = json.status === 'archive'
                record.has_changed_questions = true
                record.changed_questions_count = 1
            }
        }
        return route.fulfill({ json })
    })
    return requests
}

async function checkExpiredNestedEdit(browser) {
    const { page, card, record, writes, errors } = await openAdmin(browser)
    const [question] = Object.values(getTestQuestions(record))
    const requests = await mockQuestion(page, question, record)
    await row(page, title).dblclick()
    await field(card, 'Название').fill('Локальные правки теста')
    await button(card, 'Структура теста').click()
    const link = button(card, question.title)
    await link.click()
    const child = page.getByRole('dialog', { name: / — Вопрос$/ })
    const changed = 'Сохранённый заголовок'
    await field(child, 'Заголовок').fill(changed)

    // Обновление теста завершается уже после следующей правки вопроса.
    const refresh = Promise.withResolvers()
    await page.route('**/api/admin/tests/' + record.id, async route => {
        await refresh.promise
        await route.fallback()
    }, { times: 1 })
    const draft = 'Последняя правка вопроса'
    try {
        await button(child, 'Сохранить и закрыть').click()
        await link.click()
        await field(child, 'Заголовок').fill(draft)
    } finally {
        refresh.resolve()
    }
    await card.locator('[data-placement]').filter({ hasText: changed }).waitFor()
    await expire(page)
    await signIn(page)
    const current = page.locator('aside [aria-current="page"]')
    assert.equal(await current.textContent(), 'База вопросов')
    assert.equal(await field(card, 'Заголовок').inputValue(), draft)
    await checkGuard(page, true)
    assert.deepEqual(requests, ['GET', 'PUT', 'GET'])
    assert.equal(writes.length, 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkQuestionRefresh(browser, creating) {
    const { page, card, record, bank, reads, writes, errors } =
        await openAdmin(browser)
    const [existing] = Object.values(getTestQuestions(record))
    const [added] = questionOptions(1)
    const question = creating ? added : existing
    const name = 'Локальное название теста'
    const changed = 'Новая формулировка'
    const requests = await mockQuestion(page, question, creating ? null : record)
    if (creating) {
        bank.push(added)
        await button(page, 'Новая запись').click()
    } else {
        await row(page, title).dblclick()
    }
    await field(card, 'Название').fill(name)
    await button(card, 'Структура теста').click()
    const main = group(card, 'Основной')
    if (creating) {
        await button(main, '+ Добавить вопросы').click()
        const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
        await choice(picker, added).check()
        await button(picker, 'Добавить').click()
        await placement(main, question).getByRole('checkbox').check()
    } else {
        const safety = group(card, 'Безопасность')
        const move = combo(placement(safety, question), 'Перенести в раздел')
        await move.selectOption(record.sections[0].id)
        await field(placement(main, question), 'Баллы').fill('7,4321')
    }
    await button(main, question.title).click()
    const heading = question.title + ' — Вопрос'
    const nested = page.getByRole('dialog', { name: heading })
    await field(nested, 'Заголовок').fill(changed)
    const ids = await page.locator('dialog[open] form').evaluateAll(forms =>
        forms.map(form => form.id)
    )
    assert.equal(new Set(ids).size, 2)
    assert.equal(await button(nested, 'Сохранить').getAttribute('form'), ids[1])
    await field(nested, 'Баллы').fill('9,0001')
    await field(nested, 'Код').fill('К-24')
    await combo(nested, 'Тип').selectOption('multiple_response')
    if (!creating) {
        await combo(nested, 'Статус').selectOption('archive')
        record.revision++
        record.name = 'Правки коллеги'
    }
    await button(nested, 'Дополнительно').click()
    await field(nested, 'Количество попыток ответа').fill('5')
    // Возвращаемся к работе в тесте до ответа на фоновый GET.
    const refresh = Promise.withResolvers()
    const path = creating ? 'questions/' + question.id : 'tests/' + record.id
    await page.route('**/api/admin/' + path, async route => {
        if (route.request().method() === 'GET') {
            await refresh.promise
        }
        await route.fallback()
    })
    await button(nested, 'Сохранить и закрыть').click()
    if (creating) {
        try {
            await main.locator('button[data-placement]:focus').waitFor()
            await field(main, 'Баллы').focus()
        } finally {
            refresh.resolve()
        }
    } else {
        await button(page, 'Архивировать').click()
        bank.push(added)
        const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
        try {
            await button(main, '+ Добавить вопросы').click()
            await choice(picker, added).check()
        } finally {
            refresh.resolve()
        }
        await card.locator('[data-placement]').filter({ hasText: changed }).waitFor()
        await button(picker, 'Добавить').click()
        await placement(main, added).waitFor()
    }
    const link = button(main, changed)
    await link.waitFor()
    if (creating) {
        // Запоздалое восстановление фокуса прервало бы ввод баллов.
        await page.evaluate(() => new Promise(requestAnimationFrame))
        const input = field(main, 'Баллы')
        assert.ok(await input.evaluate(node => node.matches(':focus')))
        await input.blur()
    }
    assert.equal(writes.length, 0)
    const updated = placement(main, question)
    const attempts = field(updated, 'Количество попыток ответа')
    assert.equal(await attempts.inputValue(), '5')
    await updated.getByText('К-24').waitFor()
    await updated.getByText('Множественный выбор').waitFor()
    assert.ok(await updated.getByRole('checkbox').isChecked())
    const points = field(updated, 'Баллы')
    assert.equal(await points.inputValue(), creating ? '9.0001' : '7,4321')
    await checkGuard(page, true)
    if (creating) {
        assert.deepEqual(requests, ['GET', 'PUT', 'GET'])
        // Отмена новой правки вопроса не должна стереть снимок теста.
        await link.click()
        const child = page.getByRole('dialog', { name: changed + ' — Вопрос' })
        await field(child, 'Заголовок').fill('Отменённая правка')
        await page.keyboard.press('Escape')
        await button(page, 'Нет').click()
        await child.waitFor({ state: 'hidden' })
        await expire(page)
        await signIn(page)
        await link.waitFor()
        assert.deepEqual(requests, ['GET', 'PUT', 'GET', 'GET'])
        assert.deepEqual(reads, [])
    } else {
        assert.deepEqual(requests, ['GET', 'PUT'])
        assert.deepEqual(reads, [record.id, record.id])
        await main.getByText('Архивный').waitFor()
        await main.getByText(/Неактивный вопрос «Новая формулировка»/).waitFor()
        assert.equal(await points.getAttribute('placeholder'), '9.0001')
    }
    await button(card, 'Общие сведения').click()
    assert.equal(await field(card, 'Название').inputValue(), name)
    await button(card, 'Сохранить и закрыть').click()
    if (creating) {
        await card.waitFor({ state: 'hidden' })
        assert.equal(writes[0].method, 'POST')
    } else {
        await button(page, 'Вернуться к редактированию').click()
        assert.equal(writes[0].body.revision, record.revision - 1)
        assert.equal(writes[0].body.sections[0].items[0].points, 7.4321)
        assert.equal(await field(card, 'Название').inputValue(), name)
        await checkGuard(page, true)
    }
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkChangesBeforeClose(browser) {
    const { page, card, record, bank, writes, errors } = await openAdmin(browser)
    const [question] = Object.values(getTestQuestions(record))
    bank.push(question)
    await row(page, title).dblclick()
    await field(card, 'Код').waitFor()
    await checkGuard(page, false)
    question.revision++
    question.title = 'Новые требования'
    question.default_points = 11
    question.status = 'archive'
    record.has_archived_questions = true
    const name = 'Изменились связанные вопросы'
    const dialog = page.getByRole('dialog', { name })
    await button(card, 'Сохранить и закрыть').click()
    await dialog.getByText(/Новые требования/).waitFor()
    await button(dialog, 'Остаться в карточке').click()
    await card.getByText(/есть архивные вопросы/).waitFor()
    await checkGuard(page, false)
    await button(card, 'Структура теста').click()
    const safety = group(card, 'Безопасность')
    await safety.getByText(/Неактивный вопрос/).waitFor()
    const item = placement(safety, question)
    assert.equal(await field(item, 'Баллы').inputValue(), '2.5')
    await button(item, 'Вернуть баллы из вопроса').click()
    assert.equal(await field(item, 'Баллы').inputValue(), '11')
    question.revision++
    question.title = 'Вторая правка'
    await button(card, 'Сохранить и закрыть').click()
    await dialog.getByText(/Вторая правка/).waitFor()
    await button(dialog, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 2)
    assert.equal(writes[1].body.revision, record.revision + 1)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkMobileStructure(browser) {
    const viewport = { width: 360, height: 640 }
    const session = await openAdmin(browser, { viewport, hasTouch: true })
    const { card, page, bank, record, errors, writes } = session
    const [option] = questionOptions(1)
    option.title = 'Длинный заголовок ' + 'вопрос'.repeat(12)
    option.code = 'КОД'.repeat(12)
    bank.push(option)
    await row(page, title).tap()
    await button(page, 'Открыть выбранную запись').tap()
    await button(card, 'Структура теста').tap()
    const main = group(card, 'Основной')
    const add = button(main, '+ Добавить вопросы')
    await add.tap()
    const picker = page.getByRole('dialog', { name: 'Выбор вопросов' })
    const fits = node => node.scrollWidth <= node.clientWidth
    await choice(picker, option).tap()
    assert.ok(await picker.evaluate(fits))
    assert.ok(await picker.locator('[data-list-scroll]').evaluate(fits))
    await button(picker, 'Добавить').tap()
    const item = placement(main, option)
    assert.ok(await card.evaluate(fits))
    assert.ok(await item.evaluate(fits))
    const size = element => element.getBoundingClientRect().height
    for (const control of await item.getByRole('button').all()) {
        assert.ok(await control.evaluate(size) >= 42)
    }
    await item.getByRole('checkbox').tap()
    const attempts = field(item, 'Количество попыток ответа')
    await attempts.fill('2147483647')
    assert.ok(await item.evaluate(fits))
    await button(item, 'Вернуть попытки из вопроса').tap()
    assert.equal(await attempts.inputValue(), '1')
    const points = field(item, 'Баллы')
    await points.fill('0,0001')
    await button(item, 'Вернуть баллы из вопроса').tap()
    assert.equal(await points.inputValue(), String(option.default_points))
    await button(item, 'Заменить').tap()
    const replace = page.getByRole('dialog', { name: 'Замена вопроса' })
    await replace.getByText('Нет доступных вопросов').waitFor()
    await button(replace, 'Отмена').tap()
    const problem = {
        field: 'sections[0].items[0].question_id',
        message: 'Вопрос больше не активен'
    }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 409, json: problem }), { times: 1 })
    await button(card, 'Разделы').tap()
    await button(card, 'Сохранить').tap()
    await card.getByText(problem.message).waitFor()
    assert.ok(await button(item, option.title).evaluate(n => n.matches(':focus')))
    assert.ok(await item.getByRole('checkbox').isChecked())
    await button(item, 'Удалить').tap()
    await main.getByText('В разделе пока нет вопросов.').waitFor()
    assert.ok(await add.evaluate(node => node.matches(':focus')))
    await checkGuard(page, false)
    assert.deepEqual(writes, [])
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
    const fits = node => node.scrollWidth <= node.clientWidth
    for (const label of ['Отображение', 'Навигация', 'Обратная связь',
        'Прохождение']) {
        await button(card, label).tap()
        assert.ok(await card.evaluate(fits), label)
        assert.ok(await card.locator('[data-page]:visible').evaluate(fits), label)
    }
    await field(card, 'Количество попыток').fill('2')
    await combo(card, 'Единица времени').selectOption('hours')
    await field(card, 'Интервал между попытками').fill('1,5')
    await card.getByLabel('Разрешить улучшение успешного результата').tap()
    assert.ok(await card.evaluate(fits))
    await field(card, 'Длительность (мин.)').fill('0,01')
    await button(card, 'Структура теста').tap()
    await button(card, 'Сохранить и закрыть').tap()
    await checkError(card, 'Длительность (мин.)', /целых секунд/, 'Прохождение')
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    const actions = ['Сохранить', 'Сохранить и закрыть', '+ Новый раздел']
    for (const control of actions) {
        const box = await button(card, control).boundingBox()
        assert.ok(box.x >= 0 && box.x + box.width <= viewport.width)
        assert.ok(box.y >= 0 && box.y + box.height <= viewport.height)
    }

    await field(card, 'Длительность (мин.)').fill('0,05')
    await card.getByRole('radio', { name: /После запуска/ }).tap()
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    await button(card, 'Шкалы').tap()
    await combo(card, 'Режим проходного балла').selectOption('points')
    await field(card, 'Порог в баллах').fill('99999999999999,9999')
    assert.ok(await card.locator('[data-page]:visible').evaluate(fits))
    const label = 'Использовать шкалу оценок'
    const scale = card.getByRole('checkbox', { name: label })
    await scale.tap()
    const add = button(card, '+ Добавить границу')
    await add.tap()
    const grade = field(card, 'Оценка, граница 1')
    await grade.fill('Неудовлетворительно')
    assert.ok(await grade.evaluate(node => node.scrollWidth <= node.clientWidth))
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    await button(card, 'Удалить границу 1').tap()
    assert.ok(await add.evaluate(node => node.matches(':focus')))
    await scale.tap()
    await button(card, 'Описание').tap()
    await field(card, 'Описание теста').fill('Описание\nтеста')
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    const problem = { field: 'sections[1].name', message: 'Проверьте раздел' }
    await page.route('**/api/admin/tests/' + record.id, route =>
        route.fulfill({ status: 400, json: problem }), { times: 1 })
    await button(card, 'Сохранить').tap()
    await card.getByText(problem.message).waitFor()
    const section = button(card, 'Безопасность')
    assert.equal(await section.getAttribute('aria-current'), 'page')
    const name = field(card, 'Название')
    assert.ok(await name.evaluate(node => node.matches(':focus')))
    await combo(card, 'Выбор вопросов').selectOption('random')
    await field(card, 'Количество выдаваемых вопросов').fill('2')
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    await button(card, 'Разделы').tap()
    const table = card.getByRole('table')
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    await button(table, 'Открыть раздел «Безопасность»').tap()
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
    await checkThresholdList(browser)
    console.log('PASS Firefox: поиск и точные пороги в справочнике тестов')
    await checkRelatedHistory(browser)
    await checkCreate(browser)
    console.log('PASS Firefox: таблица, вкладки, проверка полей, POST и PUT')
    await checkAttempts(browser)
    console.log('PASS Firefox: попытки, интервал, клавиатура и черновик')
    await checkLegacySettings(browser)
    console.log('PASS Firefox: сохранение старых настроек и включение карты')
    await checkDisplay(browser)
    console.log('PASS Firefox: отображение, навигация, результаты и время')
    await checkGradingScale(browser)
    await checkThresholds(browser)
    console.log('PASS Firefox: шкала, пороги, фокус и повторное открытие')
    await checkDescription(browser)
    console.log('PASS Firefox: описание, переносы строк и сохранение с вкладки')
    await checkSectionSettings(browser)
    await checkSectionRemoval(browser)
    await checkSectionNavigation(browser)
    console.log('PASS Firefox: разделы, выборка и наследование навигации')
    await checkPicker(browser)
    console.log('PASS Firefox: поиск, страницы, выбор и шесть типов вопросов')
    await checkPlacements(browser)
    console.log('PASS Firefox: размещения, баллы, обмен и перенос вопросов')
    await checkSummary(browser)
    await checkQuestionRefresh(browser, true)
    await checkQuestionRefresh(browser, false)
    await checkChangesBeforeClose(browser)
    console.log('PASS Firefox: сводки, обновление вопросов и предупреждения')
    await checkEdit(browser)
    console.log('PASS Firefox: метаданные, точная длительность и защита закрытия')
    await checkCreateRetry(browser)
    console.log('PASS Firefox: повтор POST с исходным ключом и UUID размещения')
    await checkConflict(browser)
    console.log('PASS Firefox: отмена, ошибка и разрешение конфликта редакций')
    await checkExpiredCreate(browser)
    await checkExpiredEdit(browser)
    await checkExpiredNestedEdit(browser)
    await checkOwner(browser)
    console.log('PASS Firefox: восстановление теста и изоляция черновиков')
    await checkMobile(browser)
    await checkMobileStructure(browser)
    console.log('PASS Firefox: сенсорное управление и переход к ошибке')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
