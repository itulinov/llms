import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { after, before, test } from 'node:test'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { server } from './admin-browser-server.mjs'
import {
    analyticsPage,
    dashboard,
    distributionPage,
    group,
    metric,
    overview,
    publicationPage,
    rate,
    tablePage
} from './test-analytics-fixtures.mjs'
import {
    admin,
    attempt,
    attemptsPath,
    base,
    employee,
    first,
    id,
    now,
    other,
    part,
    protocolEvents,
    protocolQuestions,
    questionsPath,
    saved,
    second,
    section,
    testId,
    version
} from './test-result-fixtures.mjs'

const api = '/api/admin/test-analytics/'
const timezone = 'Europe/Moscow'
const initial = {
    report: 'summary', filters: {}, interval: 'day', timezone,
    period: {
        basis: 'assigned_at',
        from: '2026-12-01T21:00:00.000Z',
        to: '2026-12-31T21:00:00.000Z'
    }
}
const longName = 'Архивная организация «' + 'Подразделение'.repeat(18) + '»'
const archive = { id: other, name: longName, staff_source: 'snapshot' }
const tests = [
    { id: testId, name: 'Меры длины' }, { id: second, name: 'Меры массы' }
]
const publication = { ...tests[0], id: version, test_id: testId, version: 3 }
const people = Array.from({ length: 51 }, (_, index) => ({
    id: index === 50 ? employee : crypto.randomUUID(),
    name: index === 50 ? 'Петров' : 'Агент ' + String(index + 1).padStart(2, '0'),
    staff_source: index === 50 ? 'snapshot' : 'current'
}))

// Засчитана первая попытка. Из аналитики нужна другая, на второй странице.
// Размещение и его история принадлежат последней позиции второй страницы.
const record = {
    ...saved, credited_attempt_id: second, attempts_started: 51
}
const selected = {
    ...attempt, attempt_number: 51, is_credited: false, issued_count: 51,
    sections: [{ ...part, issued_count: 51 }]
}
const match = protocolQuestions.find(row => row.type === 'match_item')
const question = { ...match, position: 51, section_position: 51 }
const revision = {
    question_id: question.question_id,
    question_revision: question.question_revision
}
const placement = {
    test_version_id: version, section_id: section,
    item_id: question.item_id, max_score: question.max_score
}
const pair = { left_id: question.left[0].id, right_id: question.right[0].id }
const result = {
    assignment_id: id, result_id: id, collaborator_id: employee,
    test_id: testId, test_version_id: version, value: 1
}
const launch = {
    ...result, attempt_id: first, attempt_number: 51, attempt_offset: 50
}
const issued = {
    ...launch, section_id: section, protocol_section_id: section,
    item_id: question.item_id, position: 51, section_position: 51,
    question_offset: 50, section_offset: 50
}
const observations = people.map(person => {
    if (person.id === employee) {
        return issued
    }
    const key = crypto.randomUUID()
    return {
        ...issued, assignment_id: key, result_id: key, collaborator_id: person.id,
        attempt_id: crypto.randomUUID()
    }
})
const eventsPath = questionsPath + '/' + question.item_id + '/events'
const reads = new Map([
    ['/api/admin/health', { status: 'ok', database: 'connected' }],
    ['/api/admin/collaborators', { items: [], total: 0 }],
    ['/api/admin/questions', { items: [], total: 0 }],
    ['/api/admin/test-results', { items: [record], total: 1 }],
    [base, record],
    [attemptsPath, { items: [selected], total: 51 }],
    [attemptsPath + '/' + first, selected],
    [questionsPath, { items: [question], total: 51 }],
    [eventsPath, { items: protocolEvents(question), total: 1 }]
])

function pageOf(query, rows, fields) {
    const { offset, limit } = query
    const items = rows.slice(offset, offset + limit)
    return analyticsPage(query, { items, total: rows.length, ...fields })
}

function options(query) {
    const catalog = {
        tests, publications: [publication], organizations: [archive],
        employees: people, sections: [{ id: section, name: 'Основы' }],
        questions: [1, 2].map(revision => ({
            id: question.question_id, name: 'Разряд', revision
        }))
    }
    const rows = catalog[query.report].filter(row => row.name.includes(query.q))
    return pageOf(query, rows, { totals: [] })
}

const difficulty = rate('difficulty', 25, 1, 4)
const issueCount = metric('issued', 51)
const totals = dashboard(initial).totals
const success = totals.find(item => item.id === 'passed_rate')

function timeline(item) {
    const from = '2026-12-29T21:00:00.000Z'
    const to = '2026-12-30T21:00:00.000Z'
    const start = group({ from, to }, item)
    const end = group({ from: to, to: now }, item)
    return [
        { ...start, label: '2026-12-30' },
        { ...end, label: '2026-12-31', partial: true }
    ]
}

function summary(query) {
    if (query.period.basis === 'event') {
        return overview(query)
    }
    const data = dashboard(query)
    data.observed_to = now
    data.server_time = now
    data.totals.push(
        metric('completed', 8), rate('completed_rate', 80, 8, 10),
        metric('unfinished', 2), metric('overdue_unstarted', 1),
        { ...metric('average_percent', 78.25), unit: 'percent' },
        { ...metric('average_duration', 63.5), unit: 'seconds' },
        metric('retries', 3), metric('invalidated', 1)
    )
    data.excluded.push({ reason: 'diagnostic', count: 1 })
    data.series[0].points = timeline(metric('assigned', 5))
    for (const item of [metric('launches', 5), metric('completed', 4), success]) {
        data.series.push({
            group_by: 'interval', metric: item.id, points: timeline(item)
        })
    }
    const organizations = data.series.find(s => s.group_by === 'organizations')
    const org = group({ id: archive.id }, metric('results', 7))
    organizations.points.push({ ...org, label: longName })
    return data
}

function report(query) {
    const name = query.report
    if (name === 'employees') {
        const rows = people.map(person => ({
            ...group({ id: person.id }, metric('results')),
            label: person.name, staff_source: person.staff_source
        }))
        if (query.sort?.direction === 'desc') {
            rows.reverse()
        }
        return pageOf(query, rows, { totals: [metric('results', rows.length)] })
    }
    if (name === 'dynamics') {
        const item = metric('assigned', 5)
        const points = timeline(item)
        const series = [{ group_by: 'interval', metric: item.id, points }]
        return pageOf(query, points, { series, totals: [metric('assigned', 10)] })
    }
    if (name === 'publications') {
        return publicationPage(query)
    }
    if (name === 'distribution') {
        return distributionPage(query, 'match_item', pair)
    }
    const rows = {
        assignments: [{ value: 'assigned' }, [metric('assigned', 10)]],
        results: [{ value: 'failed' }, [metric('results', 8)]],
        tests: [{ id: testId }, [metric('results', 9)], 'Меры длины'],
        organizations: [{ id: other }, [metric('results', 7)], longName],
        subdivisions: [{ missing: true }, [metric('results', 3)], 'Нет данных'],
        positions: [{ id: other }, [metric('results', 2)], 'Инженер'],
        attempts: [{ number: 51 }, [metric('launches')]],
        sections: [
            { test_version_id: version, section_id: section },
            [metric('sections', 6), metric('answered', 12)], 'Основы'
        ],
        questions: [revision, [issueCount, metric('sample_size', 4), difficulty]],
        events: [revision, [metric('submitted', 5), metric('cleared', 2)]]
    }
    const [key, values, label] = rows[name]
    const selection = query.group_by === 'placement' ? placement : key
    const fields = label ? { label } : {}
    if (name === 'questions' || name === 'events') {
        Object.assign(fields, revision, {
            label: 'Единицы', question_type: question.type,
            question_content: question.content, small_sample: true
        })
    }
    return tablePage(query, values, selection, fields)
}

function details(query) {
    const { metric: key, detail_part, comparison_side } = query
    const metrics = {
        issued: issueCount, difficulty, passed_rate: success,
        launches: metric('launches', query.report === 'summary' ? 5 : 1),
        results: metric('results', 7), choices: metric('choices', 2),
        percent_count: metric('percent_count', 0)
    }
    const value = metrics[key]
    assert.ok(value, 'Неожиданный показатель детализации ' + key)
    if (key === 'issued') {
        return pageOf(query, observations, { metric: value })
    }
    const row = key === 'launches' ? launch : result
    const previous = comparison_side === 'previous'
    const amount = previous && detail_part === 'numerator' ? 5 :
        value[detail_part] ?? value.value
    const rows = Array.from({ length: amount }, (_, index) => {
        if (!index) {
            return row
        }
        const key = crypto.randomUUID()
        return { ...row, assignment_id: key, result_id: key }
    })
    return pageOf(query, rows, { metric: value })
}

const files = {
    csv: ['text/csv; charset=utf-8', '\uFEFFrow_type;value\r\ndata;42\r\n'],
    xlsx: [
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        'PK\x03\x04Проверка передачи XLSX'
    ],
    pdf: ['application/pdf', '%PDF-1.7\nПроверка передачи PDF\n%%EOF']
}

function download(query) {
    const [contentType, content] = files[query.format]
    const stamp = '_20261201T210000Z_20261231T210000Z_20261231T140200Z'
    const name = query.report + stamp + '.' + query.format
    const disposition = 'attachment; filename="' + name + '"'
    const headers = { 'Content-Disposition': disposition }
    return { headers, contentType, body: Buffer.from(content) }
}

async function serve(route, state) {
    const request = route.request()
    const { pathname, searchParams, search } = new URL(request.url())
    if (pathname === '/api/auth/login') {
        const { login } = request.postDataJSON()
        state.expired = false
        state.user = { id: other, login, role: 'admin' }
        return route.fulfill({ json: state.user })
    }
    if (!pathname.startsWith(api)) {
        assert.equal(request.method(), 'GET')
        if (pathname === '/api/auth/me') {
            const status = state.expired ? 401 : 200
            return route.fulfill({ status, json: state.user })
        }
        assert.ok(reads.has(pathname), 'Неожиданный запрос ' + pathname)
        state.reads.set(pathname, Object.fromEntries(searchParams))
        return route.fulfill({ json: reads.get(pathname) })
    }

    assert.equal(request.method(), 'POST')
    assert.equal(search, '')
    const path = pathname.slice(api.length)
    const query = request.postDataJSON()
    state.calls.push({ path, query })
    if (path === 'export') {
        const next = state.exports.shift()
        return route.fulfill(next ? await next(query) : download(query))
    }
    const handlers = { options, summary, report, details }
    assert.ok(Object.hasOwn(handlers, path), 'Неизвестный запрос ' + path)
    const json = handlers[path](query)
    return route.fulfill({ json })
}

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

function region(scope, name) {
    return scope.getByRole('region', { name, exact: true })
}

function label(scope, name) {
    return scope.getByLabel(name, { exact: true })
}

function focused(page, control) {
    return control.and(page.locator(':focus')).waitFor()
}

let browser
before(async () => {
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
    browser = await firefox.launch()
})

after(async () => {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
})

async function open(t, options = {}) {
    const page = await browser.newPage({ timezoneId: timezone, ...options })
    const errors = []
    const state = {
        calls: [], reads: new Map(), exports: [],
        user: { id: admin, role: 'admin', login: 'admin' }
    }
    t.after(async () => {
        await page.close()
        assert.deepEqual(errors, [])
    })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    page.on('console', message => {
        if (message.type() === 'error') {
            const text = message.text()
            errors.push(text)
        }
    })
    const origin = 'http://127.0.0.1:' + server.address().port
    await page.route('**/*', async route => {
        try {
            const request = route.request()
            const url = request.url()
            const target = new URL(url)
            assert.equal(target.origin, origin)
            const { pathname } = target
            if (pathname === '/' || pathname.startsWith('/assets/')) {
                const method = request.method()
                assert.equal(method, 'GET')
                await route.continue()
                return
            }
            await serve(route, state)
        } catch (error) {
            errors.push(error.message)
            await route.abort()
        }
    })
    await page.clock.setFixedTime(new Date(now))
    await page.goto(origin)
    await button(page, 'Тестирование').click()
    const menu = page.getByRole('navigation', { name: 'Меню тестирования' })
    const root = region(page, 'Аналитика тестирования')
    const filters = root.getByRole('form', { name: 'Фильтры аналитики' })
    const applied = region(root, 'Применённые фильтры')
    const selector = label(root, 'Отчёт')
    const table = root.getByRole('table', { name: 'Показатели отчёта' })
    const detail = page.getByRole('table', { name: 'Детализация показателя' })
    const ready = () => applied.getByText(/Сформировано/).waitFor()
    const last = path => {
        const call = state.calls.at(-1)
        assert.equal(call.path, path)
        return call.query
    }
    async function select(name) {
        await selector.selectOption(name)
        await ready()
        const query = last(name === 'summary' ? 'summary' : 'report')
        assert.equal(query.report, name)
        return query
    }
    assert.equal(state.calls.length, 0)
    await button(menu, 'Аналитика').click()
    await ready()
    assert.deepEqual(state.calls, [{ path: 'summary', query: initial }])
    return {
        page, root, menu, filters, applied, selector, table, detail,
        state, last, select, ready
    }
}

test('Firefox — отчёты, сортировка и раздельное состояние справочников',
    async t => {
        const view = await open(t)
        const { page, root, menu, table, selector, select, last, state } = view
        const link = button(menu, 'Аналитика')
        assert.equal(await link.getAttribute('aria-current'), 'page')
        assert.equal(await label(page, 'Поиск').count(), 0)
        assert.equal(await button(page, 'Новая запись').count(), 0)
        const reports = [
            ['assignments', 'Назначен', '10 шт.'],
            ['results', 'Не пройден', '8 шт.'],
            ['tests', 'Меры длины', '9 шт.'],
            ['publications', 'Сопоставимость ограничена', '29 шт.'],
            ['organizations', longName, '7 шт.'],
            ['subdivisions', 'Нет данных', '3 шт.'],
            ['positions', 'Инженер', '2 шт.'],
            ['attempts', 'Попытка 51', '1 шт.'],
            ['sections', 'Основы', '12 шт.'],
            ['dynamics', 'Неполный интервал', '10 шт.']
        ]
        for (const [name, title, total] of reports) {
            const query = await select(name)
            assert.equal(query.limit, 50)
            assert.equal(query.offset, 0)
            const body = await table.locator('tbody').textContent()
            assert.ok(body.includes(title), name + ' — ' + body)
            const footer = await table.locator('tfoot').textContent()
            assert.match(footer, /Итого по всей выборке/)
            assert.ok(footer.includes(total), name + ' — ' + footer)
            if (name === 'publications') {
                await table.getByText(/13\.12\.2026.*01:34:00,123456/).waitFor()
                await table.getByText(/Сравнение версий 3 → 5/).waitFor()
            }
            if (name === 'attempts') {
                assert.equal(query.attempt_scope, 'all_completed')
                await root.getByText(/все завершённые попытки/).waitFor()
            }
        }
        await select('employees')
        const rows = table.locator('tbody tr')
        assert.equal(await rows.count(), 50)
        assert.match(await rows.first().textContent(), /Текущие сведения/)
        await button(table, 'Сотрудник').click()
        await table.locator('th[aria-sort="ascending"]').waitFor()
        const sort = { field: 'name', direction: 'asc' }
        assert.deepEqual(last('report').sort, sort)
        const pages = root.getByRole('group', { name: 'Строк в отчёте' })
        await button(pages, 'Далее').click()
        const petrov = rows.filter({ hasText: 'Петров' })
        await petrov.click()
        assert.equal(last('report').offset, 50)
        assert.equal(await rows.count(), 1)
        assert.match(await petrov.textContent(), /Исторический снимок/)
        assert.match(await table.locator('tfoot').textContent(), /51 шт./)
        const requests = state.calls.length
        await button(menu, 'Результаты').click()
        const directory = page.locator('[data-record-id="' + id + '"]')
        await directory.click()
        assert.equal(await directory.getAttribute('aria-selected'), 'true')
        await link.click()
        await petrov.waitFor()
        assert.equal(await selector.inputValue(), 'employees')
        assert.equal(await petrov.getAttribute('aria-current'), 'true')
        assert.equal(state.calls.length, requests)
        await button(pages, 'Назад').click()
        await rows.filter({ hasText: 'Агент 01' }).waitFor()
        assert.equal(last('report').offset, 0)
        assert.deepEqual(last('report').sort, sort)
        await button(table, 'Сотрудник').click()
        await table.locator('th[aria-sort="descending"]').waitFor()
        assert.equal(last('report').sort.direction, 'desc')
        assert.match(await rows.first().textContent(), /Петров/)
        await button(menu, 'Результаты').click()
        await directory.waitFor()
        assert.equal(await directory.getAttribute('aria-selected'), 'true')
    })

test('Firefox — исторический поиск, зависимости, календарь и сброс', async t => {
    const { page, filters, applied, last, ready, state } = await open(t)
    const from = label(filters, 'Начало периода')
    const to = label(filters, 'Конец периода включительно')
    assert.equal(await from.inputValue(), '2026-12-02')
    assert.equal(await to.inputValue(), '2026-12-31')
    await label(filters, 'Часовой пояс').selectOption('America/New_York')
    await from.fill('2026-03-08')
    await to.fill('2026-03-08')
    await label(filters, 'Основание периода').selectOption('event')
    await button(filters, 'Дополнительные фильтры').click()
    const choose = name => button(filters, 'Выбрать · ' + name)
    const picker = page.getByRole('dialog')
    const checkboxes = picker.getByRole('checkbox')
    const confirm = button(picker, 'Выбрать')
    await choose('Тесты').click()
    await checkboxes.first().check()
    await confirm.click()
    await choose('Публикации').click()
    await picker.getByText(/Меры длины.*Версия 3/).waitFor()
    assert.deepEqual(last('options').filters, { test_ids: [testId] })
    await checkboxes.check()
    await confirm.click()
    const groups = filters.locator('summary')
    await groups.filter({ hasText: 'Кадровые данные' }).click()
    await label(filters, 'Исторический снимок').check()
    await choose('Организации').click()
    await picker.getByText(/Архивная организация.*Исторический/).waitFor()
    assert.deepEqual(last('options').filters, { staff_sources: ['snapshot'] })
    assert.equal(last('options').period, undefined)
    await checkboxes.check()
    await confirm.click()
    await choose('Сотрудники').click()
    await button(picker, 'Далее').click()
    await picker.getByText('51–51 из 51').waitFor()
    assert.equal(last('options').offset, 50)
    assert.deepEqual(last('options').filters.org_ids, [other])
    await checkboxes.check()
    await picker.getByRole('searchbox').fill('Петров')
    await button(picker, 'Найти').click()
    await picker.getByText('1–1 из 1').waitFor()
    assert.equal(last('options').q, 'Петров')
    assert.ok(await checkboxes.isChecked())
    await confirm.click()
    await applied.getByText('Активные фильтры (0)').waitFor()
    assert.equal(state.calls.filter(call => call.path === 'summary').length, 1)
    await button(filters, 'Применить').click()
    await ready()
    const query = last('summary')
    assert.equal(query.timezone, 'America/New_York')
    assert.deepEqual(query.period, {
        basis: 'event', from: '2026-03-08T05:00:00.000Z',
        to: '2026-03-09T04:00:00.000Z'
    })
    assert.deepEqual(query.filters, {
        test_ids: [testId], test_version_ids: [version], org_ids: [other],
        staff_sources: ['snapshot'], collaborator_ids: [employee]
    })
    await applied.getByText('Активные фильтры (5)').waitFor()
    await choose('Тесты').click()
    await checkboxes.first().uncheck()
    await checkboxes.last().check()
    await confirm.click()
    assert.equal(await choose('Публикации').textContent(), 'Выбрать')
    await applied.getByText(/Меры длины.*Версия 3/).waitFor()
    await button(filters, 'Обновить').click()
    await ready()
    assert.deepEqual(last('summary'), query)
    await button(filters, 'Применить').click()
    await ready()
    assert.deepEqual(last('summary').filters.test_ids, [second])
    assert.equal(last('summary').filters.test_version_ids, undefined)
    await button(filters, 'Сбросить').click()
    await ready()
    assert.deepEqual(last('summary'), initial)
    assert.equal(await from.inputValue(), '2026-12-02')
    assert.equal(await label(filters, 'Часовой пояс').inputValue(), timezone)
    await applied.getByText('Активные фильтры (0)').waitFor()
    assert.equal(await choose('Организации').textContent(), 'Выбрать')
    assert.equal(await choose('Сотрудники').textContent(), 'Выбрать')
})

test('Firefox — сводка, формула и сравнение частей показателя', async t => {
    const { page, root, detail, last } = await open(t)
    const cards = root.getByRole('article')
    assert.equal(await cards.count(), 11)
    await button(root, 'Средняя продолжительность · 63,5 с').waitFor()
    await button(root, 'Средний процент · 78,25 %').waitFor()
    await root.getByText('Без оценки успешности — 1').waitFor()
    const card = root.getByRole('article', { name: 'Успешность' })
    await card.getByText('2 из 10').waitFor()
    await card.getByText('По дате завершения').waitFor()
    await card.getByText('-30,00 п. п. к прошлому периоду').waitFor()
    await card.getByText('Как рассчитано').click()
    await card.getByText(/100 × успешные.*Без диагностических/).waitFor()
    await card.getByText(/Источник — Окончательные результаты/).waitFor()
    await card.getByText('В выборке 10 · Исключено 1').waitFor()
    const openRate = button(card, 'Успешность · 20,00 %')
    await openRate.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Успешность' })
    await detail.waitFor()
    assert.deepEqual(last('details'), {
        ...initial, metric: 'passed_rate', detail_part: 'numerator',
        offset: 0, limit: 50
    })
    assert.equal(await detail.locator('tbody tr').count(), 2)
    await button(dialog, 'Знаменатель').click()
    await dialog.getByRole('group', { name: 'Записей в выборке' })
        .getByText('Записей в выборке — 10', { exact: true }).waitFor()
    assert.equal(last('details').detail_part, 'denominator')
    assert.equal(await detail.locator('tbody tr').count(), 10)
    await button(dialog, 'Прошлый период').click()
    await dialog.getByText('50,00 %', { exact: true }).waitFor()
    assert.equal(last('details').comparison_side, 'previous')
    await button(dialog, 'Числитель').click()
    await detail.waitFor()
    assert.equal(await detail.locator('tbody tr').count(), 5)
    assert.equal(last('details').comparison_side, 'previous')
    await page.keyboard.press('Escape')
    await focused(page, openRate)
})

test('Firefox — подсказки, совпадающие точки и выбор из таблицы', async t => {
    const { page, root, detail, last } = await open(t)
    const trend = region(root, 'Назначения, запуски и завершения')
    const marks = trend.locator('svg [role="button"]')
    assert.equal(await marks.count(), 6)
    const legend = button(trend, 'Запуски')
    await legend.click()
    assert.equal(await legend.getAttribute('aria-pressed'), 'true')
    assert.equal(await marks.count(), 2)
    const point = marks.last()
    await point.hover()
    const tooltip = trend.getByRole('tooltip')
    await tooltip.waitFor()
    const text = await tooltip.textContent()
    assert.equal(text, await point.getAttribute('aria-label'))
    assert.match(text, /5 шт.*31\.12\.2026.*Неполный интервал/)
    await point.click()
    await detail.waitFor()
    const query = last('details')
    assert.equal(query.metric, 'launches')
    assert.equal(query.group_by, 'interval')
    assert.equal(await detail.locator('tbody tr').count(), 5)
    assert.deepEqual(query.selection, {
        from: '2026-12-30T21:00:00.000Z', to: now
    })
    await page.keyboard.press('Escape')
    await focused(page, point)
    await button(trend, 'Таблица').click()
    const table = trend.getByRole('table')
    assert.equal(await table.getByRole('columnheader').count(), 3)
    assert.equal(await table.getByRole('rowheader').count(), 6)
    const cell = button(table, 'Запуски · 31.12.2026')
    await cell.press('Enter')
    await detail.waitFor()
    assert.deepEqual(last('details'), query)
    await page.keyboard.press('Escape')
    await focused(page, cell)
    await button(trend, 'Диаграмма').click()
    const histogram = region(root, 'Распределение процентов')
    const bar = histogram.getByRole('button', { name: /Результаты — 0 шт/ })
    await button(histogram, 'Таблица').focus()
    await page.keyboard.press('Tab')
    await focused(page, bar)
    const hint = histogram.getByRole('tooltip')
    await hint.getByText(/0 шт.*\[0, 10\) %/).waitFor()
    await bar.press('Escape')
    await hint.waitFor({ state: 'hidden' })
    await bar.press('Space')
    await page.getByText('Нет записей по этим фильтрам.').waitFor()
    assert.deepEqual(last('details').selection, { bin: 0 })
    assert.equal(last('details').group_by, 'percent_bin')
    await page.keyboard.press('Escape')
    await focused(page, bar)
})

test('Firefox — касания, длинные подписи и таблица на ширине 360 px',
    async t => {
        const viewport = { width: 360, height: 740 }
        const { page, root, detail, last } = await open(t, {
            viewport, hasTouch: true
        })
        const chart = region(root, 'Организации · Число результатов')
        const plot = chart.getByRole('group')
        const mark = plot.getByRole('button', { name: /Архивная организация/ })
        assert.match(await mark.textContent(), /…/)
        assert.ok((await mark.getAttribute('aria-label')).includes(longName))
        await mark.tap()
        await detail.waitFor()
        assert.deepEqual(last('details').selection, { id: archive.id })
        const fits = el => el.scrollWidth <= el.clientWidth
        const dialog = page.getByRole('dialog')
        assert.ok(await dialog.evaluate(fits))
        assert.ok((await dialog.getByRole('heading').textContent())
            .includes(longName))
        await button(dialog, 'Закрыть').tap()
        await button(chart, 'Таблица').tap()
        const table = chart.getByRole('table')
        const row = table.getByRole('row').filter({ hasText: longName })
        await row.getByText('7 шт.').waitFor()
        assert.equal(await button(row, longName).textContent(), longName)
        assert.ok(await root.evaluate(fits))
        assert.ok(await page.evaluate(() =>
            document.documentElement.scrollWidth <= window.innerWidth))
        await button(chart, 'Диаграмма').tap()
        await plot.waitFor()
    })

test('Firefox — сложность, матрица ответов и история одной редакции', async t => {
    const { page, root, table, detail, select, last, ready } = await open(t)
    await select('questions')
    const row = table.locator('tbody tr')
    assert.match(await row.textContent(), /Единицы · Ред. 1.*Малая выборка/)
    const chart = region(root, 'Сложность вопросов')
    await button(chart, 'Сначала сложные').click()
    await button(chart, 'Сначала простые').waitFor()
    const sort = { field: 'difficulty', direction: 'desc' }
    assert.deepEqual(last('report').sort, sort)
    const bar = chart.getByRole('button', { name: /Сложность — 25,00 %/ })
    await bar.focus()
    const tip = chart.getByRole('tooltip')
    assert.match(await tip.textContent(), /1 из 4.*В выборке 4.*Малая выборка/)
    await bar.press('Enter')
    await detail.waitFor()
    assert.deepEqual(last('details').selection, revision)
    const filters = {
        question_ids: [question.question_id],
        question_revision: question.question_revision
    }
    await button(page, 'Ответы по редакции').click()
    await ready()
    assert.equal(last('report').report, 'distribution')
    assert.deepEqual(last('report').filters, filters)
    const matrix = region(root, 'Соответствия')
    const cell = matrix.getByRole('button', { name: /Левая → Правая/ })
    await cell.click()
    await detail.waitFor()
    assert.deepEqual(last('details').selection, pair)
    assert.equal(last('details').metric, 'choices')
    assert.deepEqual(last('details').filters, filters)
    await page.keyboard.press('Escape')
    await button(matrix, 'Таблица').click()
    const data = matrix.getByRole('table', { name: 'Соответствия' })
    await button(data, 'Левая → Правая').waitFor()
    assert.match(await data.textContent(), /2 шт.*Доля ответов — 50,00 %/)
    await button(root, 'К вопросам').click()
    await row.dblclick()
    await page.getByRole('dialog').getByText(question.content).waitFor()
    await button(page, 'Отправки по редакции').click()
    await ready()
    assert.equal(last('report').report, 'events')
    assert.deepEqual(last('report').filters, filters)
    assert.match(await row.textContent(), /5 шт.*2 шт/)
    await button(root, 'К вопросам').click()
    await ready()
    assert.deepEqual(last('report').filters, {})
})

test('Firefox — незасчитанная попытка, протокол и возврат к исходной записи',
    async t => {
        const view = await open(t)
        const { page, table, detail, select, last, filters, state, ready } = view
        const card = page.getByRole('dialog', { name: 'Проверка — Петров' })
        const row = table.locator('tbody tr')
        const escape = () => page.keyboard.press('Escape')
        await select('attempts')
        await row.press('Enter')
        const launches = button(page, 'Запуски · 1 шт.')
        await launches.press('Enter')
        const direct = button(detail, 'Попытка №51')
        await direct.click()
        const active = card.locator('button[aria-pressed="true"]')
        await active.getByText('Попытка №51', { exact: true }).waitFor()
        const secondPage = { limit: '50', offset: '50' }
        assert.deepEqual(state.reads.get(attemptsPath), secondPage)
        await escape()
        await focused(page, direct)
        await escape()
        await focused(page, launches)
        await escape()
        await select('questions')
        await label(filters, 'Группировка').selectOption('placement')
        await label(filters, 'Попытки').selectOption('all_completed')
        await button(filters, 'Применить').click()
        await ready()
        await row.press('Enter')
        const reading = button(page, 'Выдано · 51 шт.')
        await reading.press('Enter')
        await detail.waitFor()
        const query = last('details')
        assert.equal(query.attempt_scope, 'all_completed')
        assert.equal(query.group_by, 'placement')
        assert.deepEqual(query.selection, placement)
        assert.equal(await detail.locator('tbody tr').count(), 50)
        const pages = page.getByRole('group', { name: 'Записей в выборке' })
        await button(pages, 'Далее').click()
        const link = button(detail, 'Вопрос №51')
        await link.waitFor()
        assert.deepEqual(last('details'), { ...query, offset: 50 })
        assert.match(await detail.textContent(), /Попытка №51.*Вопрос №51/)
        await link.press('Enter')
        const target = card.getByRole('article', { name: 'Вопрос №51' })
        await target.getByText('Событие №1').waitFor()
        await target.locator('button[aria-expanded="true"]').waitFor()
        assert.ok((await target.textContent()).includes(question.content))
        assert.deepEqual(state.reads.get(questionsPath), {
            ...secondPage, section_id: section
        })
        const history = state.reads.get(eventsPath)
        assert.deepEqual(history, { limit: '50', offset: '0' })
        await escape()
        await focused(page, link)
        assert.equal(await detail.locator('tbody tr').count(), 1)
        await button(pages, 'Назад').click()
        await button(pages, 'Далее').waitFor()
        assert.deepEqual(last('details'), query)
        await escape()
        await focused(page, reading)
    })

test('Firefox — ошибка отчёта, повтор и отмена устаревшего запроса', async t => {
    const { page, root, selector, select, last, ready } = await open(t)
    const path = '**' + api + 'report'
    await page.route(path, route => route.fulfill({ status: 503, json: {} }),
        { times: 1 })
    await selector.selectOption('employees')
    const alert = root.getByRole('alert')
    await alert.getByText(/Сервис временно недоступен/).waitFor()
    assert.ok(await button(root, 'Экспорт').isDisabled())
    await button(alert, 'Повторить').click()
    await ready()
    assert.equal(last('report').report, 'employees')
    const gate = Promise.withResolvers()
    await page.route(path, async route => {
        await gate.promise
        const query = route.request().postDataJSON()
        await route.fulfill({ json: report(query) })
    }, { times: 1 })
    try {
        const [pending] = await Promise.all([
            page.waitForRequest(path),
            button(root, 'Обновить').click()
        ])
        await root.getByText('Загружаем отчёт…').waitFor()
        await Promise.all([
            page.waitForEvent('requestfailed', request => request === pending),
            select('positions').finally(gate.resolve)
        ])
    } finally {
        gate.resolve()
    }
    await button(root, 'Подробнее · Инженер').waitFor()
    assert.equal(await button(root, 'Подробнее · Агент 01').count(), 0)
    assert.equal(await alert.count(), 0)
})

function exportDialog(page) {
    return page.getByRole('dialog', { name: 'Экспорт отчёта' })
}

function submitExport(dialog) {
    return dialog.getByRole('button', { name: /Скачать|Сформировать заново/ })
}

// Сверяем байты, которые получил Firefox. Формирование документов проверяет API.
async function checkFile(view, source, format, personal) {
    const { page, last } = view
    const dialog = exportDialog(page)
    const [file] = await Promise.all([
        page.waitForEvent('download'),
        submitExport(dialog).click()
    ])
    const { offset, limit, ...query } = source
    assert.deepEqual(last('export'), {
        ...query, format, include_personal_data: personal
    })
    const name = source.report + '_20261201T210000Z_20261231T210000Z_' +
        '20261231T140200Z.' + format
    assert.equal(file.suggestedFilename(), name)
    assert.equal(await file.failure(), null)
    const path = await file.path()
    assert.deepEqual(await readFile(path), Buffer.from(files[format][1]))
    await file.delete()
    await dialog.getByText('Скачивание началось. Файл ' + name).waitFor()
}

test('Firefox — включение UUID сотрудников в выгрузку обзора', async t => {
    const view = await open(t)
    const { page, filters, last } = view
    const dialog = exportDialog(page)
    const consent = dialog.getByRole('checkbox')
    await button(filters, 'Дополнительные фильтры').click()
    await button(filters, 'Выбрать · Сотрудники').click()
    const picker = page.getByRole('dialog', { name: 'Сотрудники' })
    await picker.getByRole('checkbox').first().check()
    await button(picker, 'Выбрать').click()
    await button(filters, 'Применить').click()
    await view.ready()
    const filtered = last('summary')
    assert.deepEqual(filtered.filters.collaborator_ids, [people[0].id])
    await button(filters, 'Экспорт').click()
    await dialog.getByText(/только число сотрудников/).waitFor()
    assert.ok(!await consent.isChecked())
    await checkFile(view, filtered, 'csv', false)
    await consent.check()
    await checkFile(view, filtered, 'csv', true)
    assert.ok(!await consent.isChecked())
})

test('Firefox — CSV, Excel, PDF и однократное согласие на персональные данные',
    async t => {
        const view = await open(t)
        const { page, filters, root, select, last, detail } = view
        const dialog = exportDialog(page)
        const trigger = button(filters, 'Экспорт')
        const format = label(dialog, 'Формат')
        const consent = dialog.getByRole('checkbox')
        const save = button(dialog, 'Скачать')
        await trigger.click()
        assert.equal(await format.inputValue(), 'csv')
        assert.equal(await consent.count(), 0)
        await checkFile(view, initial, 'csv', false)
        await button(dialog, 'Закрыть').click()
        await focused(page, trigger)

        await select('employees')
        await button(root, 'Сотрудник').click()
        await root.locator('th[aria-sort="ascending"]').waitFor()
        await button(root, 'Далее').click()
        await button(root, 'Подробнее · Петров').waitFor()
        const employees = last('report')
        assert.equal(employees.offset, 50)
        await label(filters, 'Начало периода').fill('2026-12-15')
        await trigger.press('Enter')
        assert.ok(await save.isDisabled())
        await consent.check()
        await format.selectOption('xlsx')
        assert.ok(await save.isDisabled())
        assert.ok(!await consent.isChecked())
        await consent.check()
        await checkFile(view, employees, 'xlsx', true)
        assert.ok(!await consent.isChecked())
        assert.ok(await button(dialog, 'Сформировать заново').isDisabled())
        await page.keyboard.press('Escape')
        await focused(page, trigger)

        await button(filters, 'Сбросить').click()
        await button(root, 'Успешность · 20,00 %').click()
        await detail.waitFor()
        const query = last('details')
        const exportRows = button(page, 'Экспорт детализации')
        await exportRows.click()
        const target = label(dialog, 'Состав выгрузки')
        assert.equal(await target.inputValue(), 'detail')
        assert.ok(await save.isDisabled())
        await target.selectOption('report')
        assert.ok(await save.isEnabled())
        assert.equal(await consent.count(), 0)
        await target.selectOption('detail')
        await format.selectOption('pdf')
        await dialog.getByText(/1 000 строк и 200 страниц/).waitFor()
        await consent.check()
        await checkFile(view, query, 'pdf', true)
        await page.keyboard.press('Escape')
        await focused(page, exportRows)
    })

test('Firefox — лимиты, ошибка формата и скачивание после отмены', async t => {
    const view = await open(t)
    const { page, state, filters } = view
    const dialog = exportDialog(page)
    const downloads = []
    page.on('download', file => downloads.push(file.suggestedFilename()))
    await button(filters, 'Экспорт').click()
    const submit = submitExport(dialog)
    const errors = [
        [{ status: 422, json: {} }, /Превышен лимит документа/],
        [{ status: 429, json: {} }, /Дождитесь завершения другой выгрузки/],
        [{ status: 504, json: {} }, /Время ожидания истекло/],
        [{ status: 200, json: {} }, /неверный формат ответа/]
    ]
    for (const [response, message] of errors) {
        state.exports.push(() => response)
        await submit.click()
        await dialog.getByRole('alert').getByText(message).waitFor()
    }

    const gate = Promise.withResolvers()
    state.exports.push(async query => {
        await gate.promise
        return download(query)
    })
    try {
        const [pending] = await Promise.all([
            page.waitForRequest('**' + api + 'export'), submit.click()
        ])
        await dialog.getByText('Формируем документ…').waitFor()
        assert.ok(await label(dialog, 'Формат').isDisabled())
        await Promise.all([
            page.waitForEvent('requestfailed', request => request === pending),
            button(dialog, 'Отменить выгрузку').click().finally(gate.resolve)
        ])
    } finally {
        gate.resolve()
    }
    await dialog.getByText('Выгрузка отменена.').waitFor()
    assert.deepEqual(downloads, [])
    await checkFile(view, initial, 'csv', false)
    assert.equal(downloads.length, 1)
})

test('Firefox — истечение сессии при экспорте и вход другого администратора',
    async t => {
        const view = await open(t)
        const { page, filters, root, state, select, ready, last } = view
        await select('employees')
        await button(filters, 'Выбрать · Тесты').click()
        const picker = page.getByRole('dialog', { name: 'Тесты' })
        await picker.getByRole('checkbox').first().check()
        await button(picker, 'Выбрать').click()
        await button(filters, 'Применить').click()
        await ready()
        assert.deepEqual(last('report').filters.test_ids, [testId])
        await label(filters, 'Начало периода').fill('2026-12-17')
        await button(filters, 'Экспорт').click()
        const dialog = exportDialog(page)
        await dialog.getByRole('checkbox').check()
        state.exports.push(() => {
            state.expired = true
            return { status: 401, json: {} }
        })
        const storage = () => page.evaluate(() => [
            ...Object.entries(localStorage), ...Object.entries(sessionStorage)
        ])
        assert.deepEqual(await storage(), [])
        await button(dialog, 'Скачать').click()
        await button(page, 'Войти').waitFor()
        await root.waitFor({ state: 'detached' })
        assert.equal(await page.locator('dialog[open]').count(), 0)
        assert.deepEqual(await storage(), [])
        await label(page, 'Логин').fill('manager')
        await label(page, 'Пароль').fill('test-password')
        await button(page, 'Войти').click()
        await button(page, 'Тестирование').click()
        await button(page, 'Аналитика').click()
        await ready()
        assert.deepEqual(last('summary'), initial)
        assert.equal(await label(filters, 'Начало периода').inputValue(),
            '2026-12-02')
        assert.equal(await root.getByRole('table').count(), 0)
        await select('employees')
        await button(filters, 'Экспорт').click()
        assert.ok(!await dialog.getByRole('checkbox').isChecked())
        assert.ok(await button(dialog, 'Скачать').isDisabled())
    })

test('Firefox — сроки, баллы и ответ на редакцию вопроса во второй попытке',
    async t => {
        const { page, filters, applied, last, select, ready } = await open(t)
        await select('tests')
        await button(filters, 'Дополнительные фильтры').click()
        const picker = page.getByRole('dialog')
        const choose = name => button(filters, 'Выбрать · ' + name).click()
        const confirm = () => button(picker, 'Выбрать').click()
        const boxes = picker.getByRole('checkbox')
        await choose('Тесты')
        await boxes.first().check()
        await confirm()
        await choose('Публикации')
        await boxes.check()
        await confirm()
        const parents = { test_ids: [testId], test_version_ids: [version] }
        await choose('Разделы')
        await boxes.check()
        assert.deepEqual(last('options').filters, parents)
        await confirm()
        await choose('Вопрос и редакция')
        await picker.getByText(/Разряд.*Редакция 2/).waitFor()
        assert.deepEqual(last('options').filters, parents)
        await boxes.first().check()
        await boxes.last().check()
        assert.equal(await boxes.first().isChecked(), false)
        await confirm()
        const group = name => filters.getByRole('group', { name, exact: true })
        await label(group('Дата открытия'), 'От').fill('2026-12-04')
        await label(group('Срок завершения'), 'По').fill('2026-12-17')
        await label(group('Набранные баллы'), 'От').fill('2,5')
        await label(group('Результат, %'), 'До').fill('80')
        await label(group('Длительность, с'), 'От').fill('0')
        await label(group('Количество попыток'), 'До').fill('4')
        await label(group('Номер попытки'), 'От').fill('2')
        await label(group('Номер попытки'), 'До').fill('2')
        await label(filters, 'Оценка по шкале').fill('Хорошо')
        const items = label(filters, 'UUID размещений через пробел')
        await items.fill(question.item_id)
        await label(filters, 'Попытки').selectOption('all_completed')
        const lists = filters.locator('summary')
        await lists.filter({ hasText: 'Правильность' }).click()
        await label(filters, 'Неверный').check()
        await applied.getByText('Активные фильтры (0)').waitFor()
        await button(filters, 'Применить').click()
        await ready()
        const query = last('report')
        assert.equal(query.attempt_scope, 'all_completed')
        assert.deepEqual(query.filters, {
            ...parents, section_ids: [section], item_ids: [question.item_id],
            question_ids: [question.question_id], question_revision: 2,
            available_from: { from: '2026-12-03T21:00:00.000Z' },
            due_at: { to: '2026-12-17T21:00:00.000Z' },
            score: { min: 2.5 }, percent: { max: 80 },
            duration_seconds: { min: 0 },
            attempt_count: { max: 4 }, attempt_number: { min: 2, max: 2 },
            grades: ['Хорошо'], correctness: ['incorrect']
        })
        await applied.getByText('Срок завершения по 17.12.2026').waitFor()
        await applied.getByText('Номер попытки от 2 до 2').waitFor()
        await choose('Вопрос и редакция')
        assert.equal(await boxes.last().isChecked(), true)
        await button(picker, 'Очистить').click()
        await confirm()
        await button(filters, 'Применить').click()
        await ready()
        assert.equal(last('report').filters.question_revision, undefined)
        assert.equal(last('report').filters.question_ids, undefined)
    })
