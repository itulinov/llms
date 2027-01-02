import {
    analyticsPage,
    metric,
    overview,
    tablePage
} from './test-analytics-fixtures.mjs'
import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { server } from './admin-browser-server.mjs'
import { assignmentDetail, assignmentRow } from './portal-browser-helpers.mjs'
import { savedTest } from './test-publication-fixtures.mjs'
import {
    admin,
    attempt,
    attemptsPath,
    base,
    cancelledResult,
    confirmation,
    employee,
    end,
    first,
    id,
    invalidated,
    last,
    longAnswer,
    markup,
    now,
    operation,
    other,
    part,
    portalAttempt,
    portalResult,
    portalSection,
    portalSummary,
    protocolEvents,
    protocolQuestions,
    question,
    questionsPath,
    reason,
    reviewItems,
    reviewQuestion,
    saved,
    second,
    section,
    start,
    testId
} from './test-result-fixtures.mjs'

const record = {
    ...invalidated, credited_attempt_number: 51, attempts_started: 52,
    position_name: 'Диспетчер', subdivision_name: 'Отдел перевозок',
    org_name: 'Филиал №1', test_code: 'АТ-3', valid_until: end
}
const issued_count = protocolQuestions.length
const credited = {
    ...attempt, attempt_number: 51, issued_count,
    sections: [{ ...part, issued_count, answered_count: 8 }]
}
const unopened = {
    ...part, section_id: other.toUpperCase(), section_number: 2, name: 'Практика',
    started_at: null, finished_at: null, duration_seconds: null,
    finish_reason: null, passing_percent: null, is_passed: null,
    score: 0, score_percent: 0, answered_count: 0
}
const timed = {
    ...last, attempt_number: 52, issued_count: 2, max_score: 20,
    require_all_sections: false, sections: [{
        ...part,
        started_at: last.started_at, finished_at: last.finished_at,
        duration_seconds: last.duration_seconds, finish_reason: 'deadline',
        passing_points: 4.5, passing_percent: null, score_percent: 0,
        score: 0, name: 'Теория'
    }, unopened]
}
const legacy = {
    ...last, id: crypto.randomUUID(), attempt_number: 1, legacy: true,
    issued_count: 0, sections: [], require_all_sections: false
}
const migrated = {
    ...legacy, id: crypto.randomUUID(), attempt_number: 2, issued_count: 1
}
const imported = {
    ...protocolQuestions[0], attempt_id: migrated.id, position: 7,
    options: undefined, answered_at: null, is_correct: null, score: null,
    max_attempts: undefined
}
const importedPath = attemptsPath + '/' + migrated.id + '/questions'
const previous = Array.from({ length: 48 }, (_, i) => ({
    ...last, id: crypto.randomUUID(), attempt_number: i + 3
}))
const attempts = [legacy, migrated, ...previous, credited, timed]
const diagnostic = {
    ...saved, id: crypto.randomUUID(), collaborator_fullname: 'Иванов',
    is_passed: null, validity: 'expired', valid_until: now, attempts_started: 1
}
const assignmentPath = '/api/admin/test-assignments/' + id
const assignment = {
    ...record, status: 'completed', creation_method: 'manual',
    creation_operation_id: operation, previous_assignment_id: null,
    assigned_by: admin, assigned_by_login: 'admin', created_at: start,
    updated_at: now, available_from: null, due_at: null, effective_due_at: null,
    last_activity_at: null, expires_at: null, next_attempt_at: null,
    time_limit_seconds: null, attempts_limit: 52, attempts_remaining: 0,
    availability: 'completed', can_start: false, can_continue: false,
    can_start_next_attempt: false
}
const currentTest = { ...savedTest(), id: testId, name: 'Новая редакция' }
const employeeCard = {
    id: employee, fullname: 'Сидоров', lastname: 'Сидоров',
    is_dismiss: true, account: null, updated_at: now
}
const history = {
    action: 'invalidate', operation_id: operation, created_at: now,
    actor_login: 'admin', reason, accepted_revision: record.revision
}
const list = '/api/admin/test-results'
const results = (...items) => ({ items, total: items.length })
const responses = new Map([
    ['/api/auth/me', { id: admin, login: 'admin', role: 'admin' }],
    ['/api/admin/health', { status: 'ok', database: 'connected' }],
    ['/api/admin/collaborators', results()],
    ['/api/admin/questions', results()],
    [list, results(record, diagnostic)],
    [base, record],
    [list + '/' + diagnostic.id, diagnostic],
    [attemptsPath + '/' + first, credited],
    [attemptsPath + '/' + second, timed],
    [attemptsPath + '/' + legacy.id, legacy],
    [attemptsPath + '/' + legacy.id + '/questions', results()],
    [attemptsPath + '/' + migrated.id, migrated],
    [importedPath, results(imported)],
    [importedPath + '/' + imported.item_id + '/events', results({
        ...protocolEvents(imported)[0], event_type: 'legacy'
    })],
    [list + '/' + diagnostic.id + '/attempts/' + first, {
        ...attempt, assignment_id: diagnostic.id, is_passed: null,
        sections: [{ ...part, passing_percent: null, is_passed: null }]
    }],
    ['/api/admin/collaborators/' + employee, employeeCard],
    ['/api/admin/tests/' + testId, currentTest],
    [assignmentPath, assignment],
    [assignmentPath + '/history', results(history)]
])
const pages = new Map([
    [attemptsPath, attempts],
    [questionsPath, protocolQuestions]
])
for (const row of protocolQuestions) {
    pages.set(questionsPath + '/' + row.item_id + '/events', protocolEvents(row))
}

const blocked = Promise.withResolvers()
const errors = []
const requests = []
let fail = base

async function serve(route) {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    requests.push(pathname + '?' + searchParams)
    if (request.method() !== 'GET') {
        errors.push(request.method() + ' ' + pathname)
        return route.abort()
    }
    if (pathname === fail) {
        if (pathname === base) {
            await blocked.promise
        }
        return route.fulfill({ status: 503, json: {} })
    }
    if (pages.has(pathname)) {
        const rows = pages.get(pathname)
        const start = Number(searchParams.get('offset'))
        const size = Number(searchParams.get('limit'))
        const items = rows.slice(start, start + size)
        return route.fulfill({ json: { items, total: rows.length } })
    }
    if (pathname === attemptsPath + '/' + second + '/questions') {
        const firstQuestion = { ...question, attempt_id: second }
        const skipped = {
            ...firstQuestion, section_id: other, item_id: crypto.randomUUID(),
            position: 2, started_at: null, question_deadline: null,
            answered_at: null, answer: null, attempts_used: 0, score: 0,
            time_expired: false, is_correct: null
        }
        const filter = searchParams.get('section_id')
        const rows = [firstQuestion, skipped]
        const items = rows.filter(row => !filter || row.section_id === filter)
        return route.fulfill({ json: results(...items) })
    }
    if (!responses.has(pathname)) {
        errors.push('Неожиданный запрос ' + pathname)
        return route.abort()
    }
    return route.fulfill({ json: responses.get(pathname) })
}

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

function text(scope, name) {
    return scope.getByText(name, { exact: true })
}

// Удерживаем ответ, пока пользователь не покинет текущий экран.
// Проверяем отмену именно исходного запроса в Firefox.
async function checkCancelledRead(page, path, json, open, leave) {
    const gate = Promise.withResolvers()
    const url = '**' + path + '?limit=50&offset=0'
    await page.route(url, async route => {
        await gate.promise
        await route.fulfill({ json })
    }, { times: 1 })
    const [pending] = await Promise.all([page.waitForRequest(url), open()])
    await Promise.all([
        page.waitForEvent('requestfailed', request => request === pending),
        leave().finally(gate.resolve)
    ])
}

async function retry(card) {
    await card.getByRole('alert').waitFor()
    await text(card, 'Сервис временно недоступен.').waitFor()
    fail = null
    await button(card, 'Повторить').click()
    await card.getByRole('alert').waitFor({ state: 'detached' })
}

async function checkGeneral(page, card) {
    const nav = card.getByRole('navigation', { name: 'Разделы карточки' })
    await nav.waitFor()
    assert.deepEqual(await nav.getByRole('button').allTextContents(), [
        'Общие сведения', 'Попытки прохождения', 'Результаты разделов',
        'Протокол ответов', 'История изменений'
    ])
    assert.equal(await card.getByRole('button', { name: /Сохранить/ }).count(), 0)
    assert.equal(await button(card, 'Аннулировать результат').count(), 0)
    for (const value of [
        'Диспетчер', 'Отдел перевозок', 'Филиал №1', 'АТ-3', 'Петров',
        'Лучшая попытка', '7,4999 из 10', '75,00 %', 'Не пройден',
        '12,000001 с', 'Аннулирован', 'admin', reason
    ]) {
        await text(card, value).waitFor()
    }
    for (const [name, title] of [
        ['Открыть сотрудника', 'Сидоров — Сотрудник'],
        ['Открыть тест', 'Новая редакция — Тест'],
        ['Открыть назначение', 'Проверка — Назначение теста']
    ]) {
        const link = button(card, name)
        await link.press('Enter')
        const related = page.getByRole('dialog', { name: title, exact: true })
        await related.waitFor()
        await page.keyboard.press('Escape')
        await related.waitFor({ state: 'detached' })
        assert.ok(await link.evaluate(el => el === document.activeElement))
        await text(card, 'Петров').waitFor()
    }
    await button(card, 'История изменений').click()
    await text(card, 'Аннулирование результата').waitFor()
    await text(card, 'Причина аннулирования').waitFor()
    await text(card, 'Принятая редакция').waitFor()
    await text(card, '8').waitFor()
    await button(card, 'Открыть назначение').click()
    const name = 'Проверка — Назначение теста'
    const related = page.getByRole('dialog', { name })
    await button(related, 'История изменений').click()
    await text(related, 'Причина аннулирования').waitFor()
    await text(related, reason).waitFor()
    await text(related, 'Принятая редакция').waitFor()
    await page.keyboard.press('Escape')
    await related.waitFor({ state: 'detached' })
}

function questionRow(card, number) {
    return card.getByRole('article', { name: 'Вопрос №' + number, exact: true })
}

function answer(row) {
    return row.locator('dl').filter({ hasText: 'Ответ сотрудника' })
        .locator('dd').first()
}

function solution(row) {
    return row.locator('dl').filter({ hasText: 'Ответ сотрудника' })
        .locator('dd').nth(1)
}

async function expand(card, number) {
    const row = questionRow(card, number)
    await row.locator('button[aria-expanded="false"]').press('Enter')
    await text(row, 'Ответ сотрудника').waitFor()
    assert.equal(await card.locator('button[aria-expanded="true"]').count(), 1)
    return row
}

async function checkProtocol(page, card) {
    fail = questionsPath
    await button(card, 'Протокол ответов').click()
    await retry(card)
    await text(card, 'Вопросов в протоколе — 51').waitFor()
    assert.equal(await card.getByRole('article').count(), 50)
    assert.ok(!requests.some(path => path.includes('/events?')))
    fail = questionsPath + '/' + protocolQuestions[0].item_id + '/events'
    const one = await expand(card, 1)
    await one.getByRole('alert').waitFor()
    await text(one, '0 из 1').waitFor()
    await one.getByText(/не увеличивают счётчик отправок/).waitFor()
    assert.equal(await answer(one).textContent(), 'А')
    assert.equal(await solution(one).textContent(), markup)
    const options = one.locator('ol li > span')
    assert.deepEqual(await options.allTextContents(), ['Б', 'А', markup])
    assert.equal(await one.locator('img, b').count(), 0)
    fail = null
    await button(one, 'Повторить загрузку истории').click()
    await text(one, 'Событие №1').waitFor()
    assert.equal(requests.at(-1), requests.at(-2))
    await one.locator('button[aria-expanded="true"]').press('Space')
    await answer(one).waitFor({ state: 'detached' })

    const many = await expand(card, 2)
    await text(many, 'Множественный выбор').waitFor()
    assert.deepEqual(await many.locator('ol li strong').allTextContents(), [
        'Лишний выбор', 'Выбрано верно', 'Пропущен правильный вариант'
    ])
    assert.equal(await answer(many).textContent(), 'А, Б')
    assert.equal(await solution(many).textContent(), 'А, ' + markup)

    await page.setViewportSize({ width: 360, height: 720 })
    const gap = await expand(card, 3)
    await text(gap, 'Событие №1').waitFor()
    await text(gap, 'Содержит «<текст>»').waitFor()
    assert.equal(await text(gap, markup).textContent(), markup)
    assert.equal(await answer(gap).textContent(), longAnswer)
    assert.equal(await gap.locator('article p').textContent(), longAnswer)
    assert.equal(await text(gap, 'Отзыв\n' + markup).textContent(),
        'Отзыв\n' + markup)
    assert.equal(await text(gap, 'Разбор\n' + markup).textContent(),
        'Разбор\n' + markup)
    assert.equal(await gap.locator('img, b').count(), 0)
    const whiteSpace = el => getComputedStyle(el).whiteSpace
    assert.equal(await answer(gap).evaluate(whiteSpace), 'pre-wrap')
    assert.ok(await gap.evaluate(el => el.scrollWidth <= el.clientWidth))
    assert.ok(await card.evaluate(el => el.scrollWidth <= el.clientWidth))
    await page.setViewportSize({ width: 1280, height: 800 })

    const numeric = await expand(card, 4)
    assert.equal(await answer(numeric).textContent(), '0')
    await text(numeric, 'Время ответа истекло').waitFor()
    await text(numeric, '2 из 2').waitFor()
    await text(numeric, '31.12.2026, 15:00:10').waitFor()
    await text(numeric, 'От -10 до -0,000002 включительно').waitFor()
    await text(numeric, '1 ± 0').waitFor()
    await text(numeric, 'Отправка №2').waitFor()
    assert.deepEqual(await numeric.locator('article p').allTextContents(),
        ['-0,000001', '0'])
    const match = await expand(card, 5)
    await text(match, 'Баллы — 7,4999 из 7,4999').waitFor()
    await match.getByText(/взаимозаменяемы/).waitFor()
    assert.deepEqual(await match.locator('ol li span').allTextContents(),
        ['Б', 'А', ' Да ', 'ДА'])
    assert.equal(await answer(match).textContent(), 'Б → ДА\nА →  Да ')
    assert.equal(await solution(match).textContent(), 'Б →  Да \nА → ДА')
    const order = await expand(card, 6)
    assert.deepEqual(await order.locator('ol li span').allTextContents(),
        ['Б', 'А', markup])
    assert.equal(await answer(order).textContent(), markup + ' → Б → А')
    assert.equal(await solution(order).textContent(), 'А → Б → ' + markup)
    const textV1 = await expand(card, 7)
    assert.equal(await solution(textV1).textContent(), 'один\nдва')
    const numberV1 = await expand(card, 8)
    assert.equal(await solution(numberV1).textContent(), '0\n999999999,999999')
    await checkStorage(page)
    await checkProtocolPages(card)
    const delayed = protocolQuestions[3]
    const path = questionsPath + '/' + delayed.item_id + '/events'
    await checkCancelledRead(page, path, results(...protocolEvents(delayed)), async () => {
        const row = await expand(card, 4)
        await text(row, 'Загрузка истории ответов…').waitFor()
    }, async () => {
        const row = await expand(card, 10)
        await text(row, 'Событий ответа нет.').waitFor()
    })
    assert.equal(await card.getByRole('article', { name: /Событие №/ }).count(), 0)
    assert.equal(await answer(questionRow(card, 10)).textContent(), 'Пропущено')
}

async function checkProtocolPages(card) {
    const cleared = await expand(card, 9)
    const log = cleared.getByRole('region', { name: 'История ответов' })
    await text(log, 'Событие №50').waitFor()
    assert.equal(await answer(cleared).textContent(), 'Ответ очищен')
    assert.equal(await log.getByRole('article').count(), 50)
    assert.equal(await log.getByText(/Отправка №/).count(), 0)
    await button(log, 'Далее').click()
    await text(log, 'Событие №51').waitFor()
    await text(log, 'Ответ очищен').waitFor()
    await text(log, '31.12.2026, 15:00:01,000001').waitFor()
    assert.equal(await log.getByRole('article').count(), 1)
    assert.ok(requests.at(-1).endsWith('/events?limit=50&offset=50'))
    await button(log, 'Назад').click()
    await text(log, 'Изменение 1').waitFor()
    const skipped = await expand(card, 10)
    await text(skipped, 'Нет ответа').waitFor()
    await text(skipped, 'Событий ответа нет.').waitFor()
    const pages = card.getByRole('group', { name: 'Вопросов в протоколе' })
    await button(pages, 'Далее').click()
    await questionRow(card, 51).waitFor()
    assert.ok(requests.at(-1).endsWith('/questions?limit=50&offset=50'))
    assert.equal(await card.getByRole('article').count(), 1)
    assert.equal(await card.getByText('История ответов').count(), 0)
    await button(pages, 'Назад').press('Enter')
    await questionRow(card, 1).waitFor()
    assert.equal(await card.locator('button[aria-expanded="true"]').count(), 0)
}

async function checkAttempts(page, card) {
    const go = name => button(card, name).click()
    const details = card.getByRole('article', { name: 'Сведения о попытке' })
    const pressed = card.locator('button[aria-pressed="true"]')
    fail = attemptsPath
    await go('Попытки прохождения')
    await retry(card)
    await text(card, '51–52 из 52').waitFor()
    assert.match(await pressed.innerText(), /№51 · Засчитана/)
    await text(details, first).waitFor()
    await go('К результатам разделов')
    await text(card, 'Порог не достигнут').waitFor()
    await text(card, '75,00 %').waitFor()
    await go('Сменить попытку')
    await card.getByRole('button', { name: /Попытка №52/ }).press('Enter')
    await text(details, second).waitFor()
    await text(details, 'Истёк срок назначения').waitFor()
    await text(details, '1 ч 59 мин 47,999999 с').waitFor()
    await text(card, 'Версия 3 · Засчитана попытка №51 из 52 · Аннулирован')
        .waitFor()
    fail = attemptsPath + '/' + second
    await go('К результатам разделов')
    await retry(card)
    await text(card, '4,5 балла').waitFor()
    const practice = card.getByRole('article', { name: 'Раздел 2. Практика' })
    await text(practice, 'Раздел не открыт').waitFor()
    await text(practice, 'Нет самостоятельного условия').waitFor()
    await text(practice, '0 из 10').waitFor()
    assert.equal(await text(practice, 'Начало').count(), 0)
    await button(practice, 'К протоколу раздела').click()
    await text(card, 'Вопросов в протоколе — 1').waitFor()
    const filter = card.getByRole('combobox', { name: 'Раздел' })
    assert.equal(await filter.inputValue(), other)
    await text(card, 'Раздел 2. Практика · Позиция 1').waitFor()
    const questions = attemptsPath + '/' + second + '/questions?limit=50&offset=0'
    assert.ok(requests.includes(questions + '&section_id=' + other))
    await go('К результатам разделов')
    assert.equal(await practice.getAttribute('aria-current'), 'true')
    await go('К протоколу попытки')
    await text(card, 'Вопросов в протоколе — 2').waitFor()
    assert.ok(requests.includes(questions))
    await filter.selectOption(other)
    await text(card, 'Вопросов в протоколе — 1').waitFor()
    await text(card, 'Вопрос не открывался').waitFor()
    assert.equal(await card.getByRole('article').count(), 1)
    await filter.selectOption('')
    await text(card, 'Вопросов в протоколе — 2').waitFor()
    await go('Общие сведения')
    await text(card, '7,4999 из 10').waitFor()
    await go('Попытки прохождения')
    await text(details, second).waitFor()
    assert.match(await pressed.innerText(), /№52/)
    await go('Назад')
    await text(card, '1–50 из 52').waitFor()
    await go('Далее')
    await text(details, second).waitFor()
    await go('Назад')
    await card.getByRole('button', { name: /Попытка №1\s/ }).click()
    await text(details, legacy.id).waitFor()
    await details.getByText(/Подробные данные могут быть неполными/).waitFor()
    await go('К результатам разделов')
    await card.getByText(/результаты разделов не сохранены/).waitFor()
    assert.equal(await card.getByRole('article').count(), 0)
    await go('К протоколу попытки')
    await card.getByText(/вопросы не сохранились/).waitFor()
    await go('Попытки прохождения')
    await card.getByRole('button', { name: /Попытка №2\s/ }).click()
    await go('К протоколу попытки')
    const partial = await expand(card, 7)
    await partial.getByText(/Порядок вариантов не сохранился/).waitFor()
    await text(partial, 'Перенесённый ответ').waitFor()
    assert.equal(await partial.locator('ol').count(), 0)
    assert.equal(await answer(partial).textContent(), imported.answer.option_id)
    assert.equal(await solution(partial).textContent(), other)
    await text(partial, 'Максимум баллов — 0,0501').waitFor()
    await page.keyboard.press('Escape')
    await page.locator('tr[aria-selected="true"]:focus').waitFor()
}

async function checkDiagnostic(page) {
    await page.setViewportSize({ width: 360, height: 720 })
    const row = page.getByRole('row', { name: 'Иванов', exact: true })
    await row.press('Enter')
    const card = page.getByRole('dialog', { name: 'Проверка — Иванов' })
    await text(card, 'Диагностический тест').waitFor()
    await text(card, 'Срок истёк').waitFor()
    assert.equal(await text(card, 'Не пройден').count(), 0)
    const fits = el => el.scrollWidth <= el.clientWidth
    assert.ok(await card.evaluate(fits))
    await button(card, 'Результаты разделов').click()
    await text(card, 'Нет самостоятельного условия').waitFor()
    assert.ok(await card.evaluate(fits))
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'detached' })
}

const invalidate = 'Аннулировать результат'
const assignments = '/api/admin/test-assignments'

async function serveInvalidation(route, state) {
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const json = data => route.fulfill({ json: data })
    if (pathname === '/api/auth/me' && state.expired) {
        return route.fulfill({ status: 401 })
    }
    if (pathname === '/api/auth/login') {
        state.expired = false
        const { login } = request.postDataJSON()
        const account = login === 'admin' ? admin : other
        return json({ id: account, login, role: 'admin' })
    }
    if (pathname === base + '/invalidate' && request.method() === 'POST') {
        state.writes.push({
            body: request.postData(),
            key: request.headers()['idempotency-key']
        })
        const respond = state.replies.shift()
        if (respond) {
            return respond(route)
        }
    }
    if (request.method() !== 'GET') {
        return route.fallback()
    }
    if (pathname === base) {
        state.reads++
        if (state.failRead) {
            state.failRead = false
            return route.fulfill({ status: 503 })
        }
        return json(state.result)
    }
    if (pathname === list) {
        const filter = searchParams.get('validity')
        state.filters.push(filter)
        const hidden = filter && filter !== state.result.validity
        return json(hidden ? results() : results(state.result))
    }
    if (pathname === assignments) {
        state.assignments++
        return json(results(assignment))
    }
    if (pathname === assignmentPath + '/history') {
        return json(state.history)
    }
    return route.fallback()
}

async function openInvalidation(browser, initial = saved, filtered = false) {
    const state = {
        result: initial, reads: 0, writes: [], replies: [], filters: [],
        assignments: 0, history: results()
    }
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow' })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', serve)
    await page.route('**/api/**', route => serveInvalidation(route, state))
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    const row = page.getByRole('row', { name: 'Петров', exact: true })
    if (filtered) {
        await button(page, 'Назначения').click()
        await row.waitFor()
    }
    await button(page, 'Результаты').click()
    await row.waitFor()
    if (filtered) {
        await button(page, 'Фильтры').click()
        await page.getByLabel('Состояние результата').selectOption('current')
        await button(page, 'Применить').click()
    }
    await row.click()
    await row.press('Enter')
    const card = page.getByRole('dialog', { name: 'Проверка — Петров' })
    const dialog = page.getByRole('dialog', { name: 'Аннулирование результата' })
    const field = dialog.getByLabel('Причина аннулирования', { exact: true })
    const confirm = button(dialog, invalidate)
    const trigger = button(card, invalidate)
    const retry = button(card, 'Повторить запрос')
    await card.waitFor()
    return { state, page, card, dialog, field, confirm, trigger, retry }
}

function accept(state) {
    return route => {
        state.result = invalidated
        state.history = results(history)
        return route.fulfill({ json: confirmation })
    }
}

async function openRelatedTest(browser, options = {}) {
    const state = {
        result: saved, history: results(), reads: 0, replies: [], writes: [],
        queries: [], updates: [], test: { ...currentTest, status: 'closed' },
        person: { ...employeeCard }
    }
    const others = Array.from({ length: 50 }, (_, index) => ({
        ...saved, id: crypto.randomUUID(), collaborator_id: crypto.randomUUID(),
        collaborator_fullname: 'Петров ' + (index + 1)
    }))
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow', ...options })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', serve)
    await page.route('**/api/**', route => serveInvalidation(route, state))
    await page.route('**/api/admin/**', route => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const tests = '/api/admin/tests'
        const testPath = tests + '/' + testId
        const personPath = '/api/admin/collaborators/' + employee
        if (request.method() === 'PUT' && [testPath, personPath].includes(pathname)) {
            state.updates.push(request.postDataJSON())
            const error = pathname === testPath
                ? 'test_revision_conflict' : 'employee_changed'
            return route.fulfill({ status: 409, json: { error } })
        }
        const json = data => route.fulfill({ json: data })
        if (pathname === tests) {
            return json(results(state.test))
        }
        if (pathname === testPath) {
            return json(state.test)
        }
        if (pathname === personPath) {
            return json(state.person)
        }
        if (pathname === assignmentPath) {
            return json({ ...assignment, ...state.result })
        }
        if (pathname === list) {
            const query = Object.fromEntries(searchParams)
            state.queries.push(query)
            const rows = [...others, state.result].filter(row =>
                (!query.test_id || row.test_id === query.test_id) &&
                (!query.collaborator_id || row.collaborator_id === query.collaborator_id) &&
                (!query.validity || row.validity === query.validity) &&
                (!query.q || row.collaborator_fullname.includes(query.q)))
            const offset = Number(query.offset)
            const items = rows.slice(offset, offset + Number(query.limit))
            return json({ items, total: rows.length })
        }
        return route.fallback()
    })
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    await page.getByRole('row', { name: currentTest.name }).dblclick()
    return { page, state }
}

async function checkNestedInvalidation(page, state, dialogs) {
    const result = dialogs.nth(3)
    const open = button(result, 'Открыть назначение')
    await open.press('Enter')
    const parent = dialogs.nth(4)
    await button(parent, 'История изменений').click()
    await text(parent, 'Записей об операциях нет.').waitFor()
    const link = button(parent, 'Открыть результат')
    await link.press('Enter')
    const nested = dialogs.nth(5)
    await button(nested, invalidate).click()
    const prompt = page.getByRole('dialog', { name: 'Аннулирование результата' })
    await prompt.getByLabel('Причина аннулирования').fill(reason)
    state.replies.push(accept(state))
    await button(prompt, invalidate).click()
    await text(nested, reason).waitFor()
    assert.equal(state.writes.length, 1)
    await page.keyboard.press('Escape')
    await text(parent, reason).waitFor()
    await link.and(page.locator(':focus')).waitFor()
    // Сохранённая история по-прежнему доступна через завершённое назначение.
    await link.click()
    await text(nested, 'Аннулирован').waitFor()
    assert.equal(await button(nested, invalidate).count(), 0)
    await page.keyboard.press('Escape')
    await nested.waitFor({ state: 'detached' })
    await page.keyboard.press('Escape')
    await text(result, reason).waitFor()
    await open.and(page.locator(':focus')).waitFor()
    assert.equal(await button(result, invalidate).count(), 0)
}

async function checkRelatedResults(browser) {
    const { page, state } = await openRelatedTest(browser)
    const dialogs = page.locator('dialog[open]')
    const test = dialogs.nth(0)
    const title = test.getByRole('textbox', { name: 'Название', exact: true })
    const draft = 'Черновик закрытого теста'
    const lastName = 'Кадровый черновик'
    const row = test.getByRole('row', { name: 'Петров', exact: true })
    const byTest = { test_id: testId, limit: '50', offset: '0' }
    const byPerson = { collaborator_id: employee, limit: '50', offset: '0' }
    try {
        await title.fill(draft)
        assert.deepEqual(state.queries, [])
        await button(test, 'Результаты').click()
        await text(test, 'Петров 1').waitFor()
        const search = test.getByLabel('Поиск результатов')
        await search.fill('Петров')
        await search.press('Enter')
        await text(test, 'Петров 1').waitFor()
        const scroll = test.locator('[data-list-scroll]:visible')
        await scroll.evaluate(el => { el.scrollTop = el.scrollHeight })
        await row.click()
        const position = await scroll.evaluate(el => el.scrollTop)
        const filtered = { ...byTest, q: 'Петров' }
        const range = [filtered, { ...filtered, offset: '50' }]
        assert.deepEqual(state.queries, [byTest, ...range])
        assert.deepEqual(state.updates, [])
        await row.press('Enter')
        const result = dialogs.nth(1)
        const open = button(result, 'Открыть сотрудника')
        await open.press('Enter')
        const person = dialogs.nth(2)
        const surname = person.getByLabel('Фамилия', { exact: true })
        await surname.fill(lastName)
        await button(person, 'Результаты тестирования').click()
        const linked = person.getByRole('row', { name: 'Проверка' })
        await linked.waitFor()
        assert.deepEqual(state.queries.at(-1), byPerson)
        const validity = person.getByLabel('Состояние результата')
        await validity.selectOption('current')
        await linked.dblclick()
        const current = { ...byPerson, validity: 'current' }
        assert.deepEqual(state.queries.at(-1), current)
        // Серверные версии родителей успели измениться за время просмотра.
        state.test.revision++
        state.person.updated_at = '2026-12-31T14:15:00Z'
        await checkNestedInvalidation(page, state, dialogs)
        await page.keyboard.press('Escape')
        await text(person, 'Результатов не найдено.').waitFor()
        await person.locator('input[aria-label="Поиск результатов"]:focus').waitFor()
        assert.equal(await validity.inputValue(), 'current')
        assert.deepEqual(state.queries.slice(-2), [current, current])
        await button(person, 'Общие сведения').click()
        assert.equal(await surname.inputValue(), lastName)
        await button(person, 'Сохранить').click()
        await button(person, 'Загрузить актуальную карточку').waitFor()
        assert.equal(state.updates[0].updated_at, employeeCard.updated_at)
        assert.equal(state.updates[0].lastname, lastName)
        await page.keyboard.press('Escape')
        await button(page.getByRole('dialog', { name: 'Внимание' }), 'Нет').click()
        await text(result, 'Аннулирован').waitFor()
        await open.and(page.locator(':focus')).waitFor()
        await page.keyboard.press('Escape')
        await text(row, 'Аннулирован').waitFor()
        assert.deepEqual(state.queries.slice(-2), range)
        assert.equal(await search.inputValue(), 'Петров')
        assert.equal(await row.getAttribute('aria-selected'), 'true')
        assert.ok(await row.evaluate(el => el === document.activeElement))
        assert.equal(await scroll.evaluate(el => el.scrollTop), position)
        await button(test, 'Общие сведения').click()
        assert.equal(await title.inputValue(), draft)
        await button(test, 'Сохранить').click()
        await button(page, 'Вернуться к редактированию').click()
        assert.equal(state.updates.length, 2)
        assert.equal(state.updates[1].revision, currentTest.revision)
        assert.equal(state.updates[1].name, draft)
    } catch (error) {
        console.error(state.queries, await dialogs.last().innerText())
        throw error
    } finally {
        await page.close()
    }
}

async function checkRelatedTouch(browser) {
    const viewport = { width: 375, height: 812 }
    const { page, state } = await openRelatedTest(browser, { hasTouch: true, viewport })
    const card = page.getByRole('dialog', { name: 'Новая редакция — Тест' })
    const result = page.getByRole('dialog', { name: 'Проверка — Петров' })
    const row = card.getByRole('row', { name: 'Петров', exact: true })
    const search = card.getByLabel('Поиск результатов')
    const open = button(card, 'Открыть выбранную запись')
    try {
        await button(card, 'Результаты').tap()
        await card.getByLabel('Состояние результата').selectOption('current')
        await text(card, 'Петров 1').waitFor()
        const scroll = card.locator('[data-list-scroll]:visible')
        await scroll.evaluate(el => { el.scrollTop = el.scrollHeight })
        await row.locator('td').first().tap()
        assert.ok(await card.evaluate(el => el.scrollWidth <= el.clientWidth))
        const before = state.queries.length
        await open.tap()
        await button(result, 'Закрыть карточку').tap()
        await open.and(page.locator(':focus')).waitFor()
        assert.equal(state.queries.length, before)
        await open.tap()
        await button(result, invalidate).tap()
        const prompt = page.getByRole('dialog', { name: 'Аннулирование результата' })
        await prompt.getByLabel('Причина аннулирования').fill(reason)
        state.replies.push(accept(state))
        await button(prompt, invalidate).tap()
        await text(result, reason).waitFor()
        await button(result, 'Закрыть карточку').tap()
        await row.waitFor({ state: 'detached' })
        assert.ok(await open.isDisabled())
        await search.and(page.locator(':focus')).waitFor()
    } finally {
        await page.close()
    }
}

async function checkAnalyticsLink(browser) {
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow' })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    const result = { ...saved, credited_attempt_number: 51, attempts_started: 52 }
    const state = { result, reads: 0, replies: [], writes: [] }
    state.replies.push(route => {
        state.result = { ...result, ...confirmation, validity: 'invalidated',
            invalidated_by: admin, invalidated_by_login: 'admin',
            invalidation_reason: reason, invalidated_at: now }
        return route.fulfill({ json: confirmation })
    })
    const issued = protocolQuestions.find(row => row.cleared)
    const target = {
        result_id: id, assignment_id: id, collaborator_id: employee,
        test_id: testId, test_version_id: saved.test_version_id,
        attempt_id: first, attempt_number: 51, attempt_offset: 50,
        item_id: issued.item_id, section_id: section,
        position: issued.position, section_position: issued.section_position,
        question_offset: 0, section_offset: 0, value: 1,
        sequence_number: 51, event_offset: 50
    }
    const selection = {
        question_id: issued.question_id,
        question_revision: issued.question_revision
    }
    const others = Array.from({ length: 24 }, () => {
        const key = crypto.randomUUID()
        return { ...target, assignment_id: key, result_id: key }
    })
    const details = []
    await page.route('**/api/**', serve)
    await page.route('**/api/**', route => serveInvalidation(route, state))
    await page.route('**/api/admin/test-analytics/*', route => {
        const query = route.request().postDataJSON()
        const send = json => route.fulfill({ json })
        if (query.report === 'summary') {
            return send(overview(query))
        }
        if (query.report === 'questions') {
            return send(analyticsPage(query))
        }
        const items = state.result.invalidated_at ? others : [...others, target]
        const total = items.length
        const cleared = { ...metric('cleared', total), sample_size: total }
        if (query.detail_part) {
            details.push(query)
            return send(analyticsPage(query, { items, metric: cleared, total }))
        }
        return send(tablePage(query, [cleared], selection, { label: 'Очистка' }))
    })
    try {
        await page.goto('http://127.0.0.1:' + server.address().port)
        await button(page, 'Тестирование').click()
        await button(page, 'Аналитика').click()
        await page.getByLabel('Отчёт', { exact: true }).selectOption('questions')
        await button(page, 'История отправок').click()
        const scope = page.getByLabel('Попытки', { exact: true })
        await scope.selectOption('all_completed')
        const report = page.getByRole('table', { name: 'Показатели отчёта' })
        await report.locator('tbody tr').press('Enter')
        const reading = button(page, 'Очистки · 25 шт.')
        await reading.press('Enter')
        const table = page.getByRole('table', { name: 'Детализация показателя' })
        const link = button(table, 'Событие №51').last()
        await link.scrollIntoViewIfNeeded()
        const top = () => table.evaluate(el => el.parentElement.scrollTop)
        const scrolled = await top()
        assert.ok(scrolled > 0)
        const card = page.getByRole('dialog', { name: 'Проверка — Петров' })
        const event = card.locator('article[aria-current="true"]')
        await link.click()
        await text(event, 'Событие №51').waitFor()
        const visible = await event.evaluate(el => {
            const rect = el.getBoundingClientRect()
            return rect.top >= 0 && rect.bottom <= innerHeight
        })
        assert.ok(visible)
        await button(card, 'Попытки прохождения').click()
        await card.locator('button[aria-pressed="true"]').waitFor()
        await page.keyboard.press('Escape')
        await link.and(page.locator(':focus')).waitFor()
        assert.equal(await top(), scrolled)
        assert.equal(details.length, 1)
        await link.press('Enter')
        await text(event, 'Событие №51').waitFor()
        await button(card, invalidate).click()
        const name = 'Аннулирование результата'
        const dialog = page.getByRole('dialog', { name })
        await dialog.getByLabel('Причина аннулирования').fill(reason)
        await button(dialog, invalidate).click()
        await dialog.waitFor({ state: 'detached' })
        await button(card, 'Закрыть карточку').click()
        await text(page, 'Данные обновились.').waitFor()
        await page.locator('[data-detail-close]:focus').waitFor()
        assert.equal(details.length, 2)
        assert.deepEqual(details[0], details[1])
        assert.equal(details[1].attempt_scope, 'credited')
        assert.deepEqual(details[1].selection, selection)
        await page.keyboard.press('Escape')
        const updated = button(page, 'Очистки · 24 шт.')
        await updated.and(page.locator(':focus')).waitFor()
        await page.keyboard.press('Escape')
        assert.equal(await scope.inputValue(), 'all_completed')
    } finally {
        await page.close()
    }
}

async function checkInvalidation(browser) {
    const view = await openInvalidation(browser, saved, true)
    const { state, page, card, dialog, field, confirm, trigger, retry } = view
    await trigger.press('Enter')
    await dialog.getByText(/Сотрудник — Петров.*Проверка.*версия 3.*необратимо/s)
        .waitFor()
    const active = el => el === document.activeElement
    assert.ok(await field.evaluate(el => el.required))
    assert.ok(await field.evaluate(active))
    await field.fill(reason)
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'detached' })
    assert.ok(await trigger.evaluate(active))
    await trigger.click()
    assert.equal(await field.inputValue(), '')
    await field.fill('   ')
    await confirm.click()
    await text(dialog, 'Укажите причину аннулирования.').waitFor()
    assert.ok(await field.evaluate(active))
    assert.equal(await field.getAttribute('aria-invalid'), 'true')
    await button(dialog, 'Отмена').click()
    assert.ok(await trigger.evaluate(active))
    assert.equal(state.writes.length, 0)

    const waiting = Promise.withResolvers()
    state.replies.push(async route => {
        await waiting.promise
        await route.abort()
    })
    await trigger.click()
    await field.fill(' ' + reason + ' ')
    try {
        await confirm.evaluate(el => {
            el.click()
            el.click()
        })
        await text(dialog, 'Выполняется аннулирование…').waitFor()
        assert.ok(await confirm.isDisabled())
        assert.ok(await button(dialog, 'Отмена').isDisabled())
        await page.keyboard.press('Escape')
        assert.ok(await dialog.isVisible())
    } finally {
        waiting.resolve()
    }
    await text(card, 'Подтверждение не получено').waitFor()
    await text(card, reason).waitFor()
    await checkStorage(page)
    assert.equal(state.writes.length, 1)
    const [sent] = state.writes
    assert.deepEqual(JSON.parse(sent.body), { revision: saved.revision, reason })
    assert.match(sent.key, /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/)
    await page.keyboard.press('Escape')
    const name = 'Закрыть карточку результата?'
    const close = page.getByRole('dialog', { name })
    await close.getByText(/Сервер мог аннулировать результат/).waitFor()
    await button(close, 'Отмена').click()
    assert.ok(await retry.evaluate(active))

    state.failRead = true
    state.replies.push(accept(state))
    await retry.click()
    await text(card, 'Результат аннулирован').waitFor()
    await text(card, 'Сервис временно недоступен.').waitFor()
    assert.deepEqual(state.writes, [sent, sent])
    assert.equal(state.reads, 2)
    const selected = page.locator('[data-record-id="' + id + '"]')
    await selected.waitFor({ state: 'detached' })
    assert.deepEqual(state.filters, [null, 'current', 'current'])
    await retry.press('Enter')
    await text(card, 'Аннулирован').waitFor()
    assert.equal(state.writes.length, 2)
    assert.equal(state.reads, 3)
    assert.equal(await trigger.count(), 0)
    await card.locator('nav [aria-current="page"]:focus').waitFor()
    await text(card, reason).waitFor()
    await page.keyboard.press('Escape')
    await page.locator('input[aria-label="Поиск"]:focus').waitFor()
    const filter = page.getByLabel('Состояние результата')
    assert.equal(await filter.inputValue(), 'current')
    const refreshed = page.waitForRequest(req => req.url().includes(assignments))
    await button(page, 'Назначения').click()
    await refreshed
    await selected.waitFor()
    assert.equal(state.assignments, 2)
    await page.close()
}

async function checkConflict(browser) {
    const view = await openInvalidation(browser)
    const { state, page, card, field, confirm, trigger } = view
    const message = 'Редакция результата изменилась'
    state.replies.push(route => {
        state.result = { ...invalidated, invalidation_reason: 'Другая причина' }
        return route.fulfill({
            status: 409,
            json: { error: 'test_assignment_revision_conflict', message }
        })
    })
    await trigger.click()
    await field.fill(reason)
    await confirm.click()
    await text(card, message).waitFor()
    await text(card, reason).waitFor()
    assert.equal(state.reads, 1)
    assert.equal(await button(card, 'Повторить запрос').count(), 0)
    assert.equal(await trigger.count(), 0)
    const reload = button(card, 'Загрузить актуальную карточку')
    state.failRead = true
    await reload.click()
    await text(card, 'Сервис временно недоступен.').waitFor()
    await text(card, reason).waitFor()
    await reload.click()
    await text(card, 'Другая причина').waitFor()
    assert.equal(await text(card, reason).count(), 0)
    assert.equal(state.writes.length, 1)
    assert.equal(state.reads, 3)
    await page.close()
}

async function signIn(page, login) {
    await page.getByLabel('Логин', { exact: true }).fill(login)
    await page.getByLabel('Пароль', { exact: true }).fill('test-password')
    await button(page, 'Войти').click()
}

async function checkSession(browser, login) {
    const view = await openInvalidation(browser)
    const { state, page, card, field, confirm, trigger, retry } = view
    state.replies.push(route => {
        state.expired = true
        return route.fulfill({ status: 401 })
    })
    await trigger.click()
    await field.fill(reason)
    await confirm.click()
    await signIn(page, login)
    if (login !== 'admin') {
        await button(page, 'Тестирование').waitFor()
        assert.equal(await page.locator('dialog[open]').count(), 0)
        assert.equal(await text(page, reason).count(), 0)
        await button(page, 'Тестирование').click()
        await button(page, 'Результаты').click()
        await page.getByRole('row', { name: 'Петров' }).press('Enter')
        await trigger.click()
        assert.equal(await field.inputValue(), '')
        assert.equal(state.writes.length, 1)
        await page.keyboard.press('Escape')
        await page.close()
        return
    }
    await text(card, 'Подтверждение не получено').waitFor()
    await text(card, reason).waitFor()
    assert.equal(state.writes.length, 1)
    assert.equal(state.reads, 1)
    state.replies.push(accept(state))
    await retry.click()
    await text(card, 'Аннулирован').waitFor()
    assert.equal(state.writes.length, 2)
    assert.deepEqual(state.writes[1], state.writes[0])
    await page.close()
}

async function checkHistory(browser) {
    const expired = { ...saved, validity: 'expired', valid_until: end }
    const view = await openInvalidation(browser, expired)
    const { page, state, card, trigger, dialog, field, confirm } = view
    await page.setViewportSize({ width: 360, height: 720 })
    const create = {
        action: 'create', operation_id: other, created_at: start,
        actor_login: 'автор назначения'
    }
    state.history = results(create)
    await button(card, 'История изменений').click()
    await text(card, 'автор назначения').waitFor()
    state.replies.push(route => {
        state.result = { ...invalidated, valid_until: end }
        state.history = results(history, create)
        return route.fulfill({ json: confirmation })
    })
    await trigger.click()
    assert.ok(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth))
    await field.fill(reason)
    await confirm.press('Enter')
    await text(card, 'Аннулирование результата').waitFor()
    await text(card, 'автор назначения').waitFor()
    await text(card, '31.12.2026, 17:02:00').waitFor()
    await text(card, 'admin').waitFor()
    await text(card, reason).waitFor()
    await text(card, 'Принятая редакция').waitFor()
    await text(card, '8').waitFor()
    assert.equal(await card.getByRole('article').count(), 2)
    assert.equal(await trigger.count(), 0)
    assert.equal(state.writes.length, 1)
    await page.close()

    const old = await openInvalidation(browser, invalidated)
    old.state.history = {
        ...results(), legacy_invalidation: {
            invalidated_at: now, invalidated_by: admin,
            invalidated_by_login: 'admin', invalidation_reason: reason,
            revision: 8
        }
    }
    await button(old.card, 'История изменений').click()
    await text(old.card, 'Аннулирование по данным назначения').waitFor()
    await text(old.card, '31.12.2026, 17:02:00').waitFor()
    await text(old.card, 'admin').waitFor()
    await text(old.card, reason).waitFor()
    assert.equal(await text(old.card, 'Принятая редакция').count(), 0)
    const empty = text(old.card, 'Записей об операциях нет.')
    assert.equal(await empty.isVisible(), false)
    await old.page.close()
}

const portalPath = '/api/portal/test-assignments'
const mePath = '/api/portal/auth/me'
const owner = { id: employee, login: 'anna' }
const completed = {
    status: 'completed', availability: 'completed', can_start: false,
    attempts_started: 1, attempts_remaining: 0, can_finalize: false, can_start_next_attempt: false
}

async function portalPage(browser) {
    const page = await browser.newPage({
        viewport: { width: 320, height: 620 }, hasTouch: true, timezoneId: 'Europe/Moscow'
    })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    return page
}

async function checkStorage(page) {
    const storage = await page.evaluate(async () => ({
        local: localStorage.length, session: sessionStorage.length,
        databases: await indexedDB.databases(), caches: await caches.keys()
    }))
    assert.deepEqual(storage, { local: 0, session: 0, databases: [], caches: [] })
}

async function checkMessageOnly(page, message) {
    const content = page.locator('#result-content')
    await text(content, message).waitFor()
    assert.equal(await content.textContent(), message)
    assert.equal(await content.locator('article, nav, button, select, dl').count(), 0)
    assert.doesNotMatch(await page.locator('body').textContent(),
        /Баллы|Засчитана попытка|Результаты разделов|История попыток|Разбор вопросов|Ваш ответ|Правильный ответ|7,4999/)
    await checkStorage(page)
}

async function checkPortalReview(page, panel) {
    const cards = panel.getByRole('article')
    assert.equal(await cards.count(), 50)
    const facts = index => cards.nth(index).locator('dd').allTextContents()
    assert.deepEqual(await facts(0), ['А', 'Неверно', markup])
    assert.deepEqual(await facts(1), ['А\nБ', 'Неверно', 'А\n' + markup])
    assert.deepEqual(await cards.nth(1).locator('li strong').allTextContents(), [
        'Лишний выбор', 'Выбрано верно', 'Пропущен правильный вариант'
    ])
    assert.deepEqual(await facts(2), [
        longAnswer, 'Неверно', 'Равно « Условие\n1 »\nСодержит «<текст>»',
        'Отзыв\n' + markup, 'Разбор\n' + markup
    ])
    const numeric = await facts(3)
    assert.equal(numeric[0], '0')
    assert.match(numeric[2], /От -10 до -0,000002 включительно\n1 ± 0$/)
    assert.deepEqual(await facts(4), ['Б → ДА\nА →  Да ', 'Верно', 'Б →  Да \nА → ДА'])
    assert.deepEqual(await facts(5), [markup + ' → Б → А', 'Неверно', 'А → Б → ' + markup])
    assert.deepEqual(await facts(6), ['Ответ', 'Неверно', 'один\nдва'])
    assert.deepEqual(await facts(7), ['-0,000001', 'Неверно', '0\n999999999,999999'])
    assert.equal(await panel.locator('img, b').count(), 0)
    await checkStorage(page)
}

// Читаем ответы назначений, включая ошибки и фоновую загрузку.
// При получении фокуса Firefox может дополнительно запустить проверку сессии.
function observePortal(page) {
    const replies = []
    page.on('response', response => {
        const { pathname, search } = new URL(response.url())
        if (pathname.startsWith(portalPath)) replies.push({ path: pathname + search, response })
    })
    return async (...paths) => {
        assert.deepEqual(replies.map(row => row.path), paths)
        return Promise.all(replies.splice(0).map(row => row.response.json()))
    }
}

const solutions = ['answer', 'is_correct', 'correct_answers', 'correct_conditions', 'explanation']

function checkAbsentFields(value, forbidden) {
    if (!value || typeof value !== 'object') return
    for (const [key, child] of Object.entries(value)) {
        assert.ok(!forbidden.includes(key), 'Запрещённое поле в ответе Portal — ' + key)
        checkAbsentFields(child, forbidden)
    }
}

async function checkPendingSession(page) {
    const checking = Promise.withResolvers()
    await page.route('**' + mePath, async route => {
        await checking.promise
        await route.fulfill({ json: owner })
    }, { times: 1 })
    try {
        await page.evaluate(() => window.dispatchEvent(new Event('focus')))
        await page.locator('#profile').waitFor({ state: 'hidden' })
        assert.equal(await page.locator('#result-content').innerHTML(), '')
        await checkStorage(page)
    } finally {
        checking.resolve()
    }
}

async function checkPortal(browser) {
    const page = await portalPage(browser)
    const path = portalPath
    const row = assignmentRow(11, {
        ...completed, id, test_name: portalSummary.test_name, version: portalSummary.version,
        attempts_started: 51, attempts_limit: 51
    })
    const waiting = assignmentRow(12, {
        status: 'in_progress', availability: 'next_attempt_available', can_start: false,
        attempts_started: 1, attempts_remaining: 1, can_finalize: true, can_start_next_attempt: true
    })
    const rows = [...Array.from({ length: 10 }, (_, i) => assignmentRow(i)), row, waiting]
    for (const item of rows) item.server_time = now
    const parts = [portalSection, { ...portalSection, section_id: other, name: 'Практика' + 'Я'.repeat(200) }]
    const result = { ...portalResult, summary: { ...portalSummary, sections: parts } }
    const history = Array.from({ length: 51 }, (_, i) => i ? {
        ...portalAttempt, attempt_number: i + 1, is_credited: false,
        started_at: new Date(Date.parse(start) + i * 60000).toISOString(),
        finished_at: new Date(Date.parse(start) + i * 60000 + 12000).toISOString()
    } : portalAttempt)
    const listOffsets = [], reads = [], commands = []
    const gate = Promise.withResolvers()
    const url = path + '/' + id + '/result'
    await page.route('**/api/**', async route => {
        const request = route.request()
        const { pathname, searchParams: query } = new URL(request.url())
        const send = json => route.fulfill({ json })
        const offset = Number(query.get('offset'))
        const slice = items => send({
            total: items.length, items: items.slice(offset, offset + Number(query.get('limit')))
        })
        if (request.method() === 'GET') {
            if (pathname === mePath) return send(owner)
            if (pathname === path) {
                listOffsets.push(offset)
                return slice(rows)
            }
            if (pathname === path + '/' + waiting.id) return send(assignmentDetail(waiting))
            if (pathname === path + '/' + waiting.id + '/result') return send({ completion_message: 'Тест завершён.' })
            reads.push(pathname + '?' + query)
            if (pathname === url && reads.length === 1) {
                await gate.promise
                return route.abort()
            }
            if (pathname === url) return send(result)
            if (pathname === url + '/attempts') return slice(history)
            if (pathname === url + '/review') {
                const filter = query.get('section_id')
                return slice(reviewItems.filter(item => !filter || item.section_id === filter))
            }
        } else if (pathname === path + '/' + waiting.id + '/play') {
            commands.push(request.postDataJSON())
            Object.assign(waiting, completed)
            return send({
                assignment_id: waiting.id, revision: 2, status: 'completed', server_time: waiting.server_time,
                assignment: {
                    attempt_number: 1, attempt_limit: 2, attempts_remaining: 0, is_final: true, can_start_next: false
                },
                result: { completion_message: 'Тест завершён.' }
            })
        }
        errors.push(request.method() + ' ' + pathname)
        return route.abort()
    })
    async function focused(locator) {
        await locator.waitFor()
        assert.ok(await locator.evaluate(el => document.activeElement === el), 'Потерян фокус ' + locator)
    }
    const fits = async () => assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    const panel = page.locator('#test-result')
    const title = panel.locator('h3')
    const list = page.locator('#my-tests')
    const open = button(list, 'Посмотреть результат')
    const back = button(panel, 'Вернуться к списку')
    const next = button(panel, 'Следующая страница')
    await page.goto('http://127.0.0.1:' + server.address().port + '/portal/')
    await button(list, 'Следующая страница').press('Enter')
    await text(list, 'Показаны тесты 11–12 из 12').waitFor()
    assert.equal(await open.count(), 1)
    await open.press('Enter')
    await text(panel, 'Загружаем результат…').waitFor()
    await focused(title)
    gate.resolve()
    const retry = button(panel, 'Повторить запрос')
    await focused(retry)
    await retry.press('Enter')
    await text(panel, 'Тест не пройден').waitFor()
    assert.deepEqual(reads, [url + '?', url + '?'])
    await focused(title)
    await page.keyboard.press('Tab')
    await focused(back)
    await fits()
    await button(panel, 'История попыток').tap()
    await text(panel, 'Попытка 1 · Засчитана').waitFor()
    await next.press('Enter')
    await text(panel, 'Попытка 51').waitFor()
    await focused(title)
    await button(panel, 'Итог').press('Enter')
    await button(panel, 'Разобрать вопросы раздела').first().tap()
    await text(panel, 'Число с условиями').waitFor()
    assert.equal(await panel.getByLabel('Раздел теста').inputValue(), section)
    await checkPortalReview(page, panel)
    await fits()
    await next.press('Enter')
    await text(panel, 'Страница 2 из 2').waitFor()
    const lastRead = url + '/review?limit=50&offset=50&section_id=' + section
    assert.equal(reads.at(-1), lastRead)
    await checkPendingSession(page)
    await text(panel, 'Страница 2 из 2').waitFor()
    assert.deepEqual(reads.slice(-2), [url + '?', lastRead])
    const filter = panel.getByLabel('Раздел теста')
    await filter.focus()
    await filter.selectOption(other)
    await text(panel, 'Нет вопросов для показа.').waitFor()
    await focused(filter)
    await page.keyboard.press('Tab')
    await focused(button(panel, 'К началу страницы'))
    await page.keyboard.press('Enter')
    await focused(title)
    await page.keyboard.press('Escape')
    await focused(open)
    assert.deepEqual(listOffsets, [0, 10, 10])
    assert.deepEqual(commands, [])

    // Пока была открыта инструкция, окно повторного запуска закончилось.
    const received = observePortal(page)
    const target = path + '/' + waiting.id
    await button(list, 'Открыть инструкцию').tap()
    await button(list, 'Открыть итоги попытки').tap()
    const dialog = page.getByRole('dialog')
    await text(dialog, 'Назначение завершено').waitFor()
    const [, state] = await received(target, target + '/play')
    assert.deepEqual(state.result, { completion_message: 'Тест завершён.' })
    checkAbsentFields(state, [...solutions, 'feedback', 'credited_result', 'score', 'is_passed', 'grade'])
    assert.equal(await dialog.locator('dl, article').count(), 0)
    await button(dialog, 'Посмотреть результат').press('Enter')
    await checkMessageOnly(page, 'Тест завершён.')
    assert.deepEqual(await received(target + '/result'), [state.result])
    assert.equal(await dialog.count(), 0)
    await back.tap()
    await focused(page.locator('#open-result-' + waiting.id))
    assert.deepEqual(listOffsets, [0, 10, 10, 10])
    assert.deepEqual(commands, [{ action: 'state' }])
    await page.close()
}

async function portalAccessFixtures(page) {
    const list = portalPath + '?limit=10&offset=0'
    const review = '/review?limit=50&offset=0'
    const attempts = '/attempts?limit=50&offset=0'
    const rows = []
    const api = new Map([[mePath, owner]])
    function publication(name, summary) {
        const row = assignmentRow(rows.length + 1, {
            ...completed, test_name: name, version: summary.version, server_time: now
        })
        rows.push(row)
        const url = portalPath + '/' + row.id + '/result'
        api.set(url, { ...portalResult, summary: { ...summary, test_name: name } })
        return { url, open: page.locator('#open-result-' + row.id) }
    }
    const feedback = publication('Только отзыв', {
        ...portalSummary, score: undefined, max_score: undefined, score_percent: undefined,
        sections: [{ section_id: section, is_passed: false }]
    })
    const summary = publication('Без разбора', { ...portalSummary, can_review: false })
    const partial = publication('Старый тест', { ...portalSummary, legacy: true, sections: [] })
    const { item_id, section_id, type, content, options } = reviewItems[0]
    api.set(list, results(...rows))
    api.set(feedback.url + review, results({
        item_id, section_id, type, content, options, feedback: 'Повторите материал'
    }))
    api.set(summary.url + attempts, results(portalAttempt))
    api.set(partial.url + review, results(reviewQuestion(imported)))
    await page.route('**/api/**', route => {
        const request = route.request()
        const { pathname, search } = new URL(request.url())
        const path = pathname + search
        if (request.method() !== 'GET' || !api.has(path)) {
            errors.push(request.method() + ' ' + path)
            return route.abort()
        }
        const reply = api.get(path)
        if (reply === 404) {
            return route.fulfill({ status: 404, json: {
                error: 'test_result_not_found', field: 'id', message: 'Результат не найден или недоступен'
            } })
        }
        return route.fulfill({ json: reply })
    })
    return { api, list, attempts, review, feedback, summary, partial }
}

async function checkExpiredPortal(page, received, path, list) {
    const unauthorized = route => route.fulfill({ status: 401, json: { error: 'Unauthorized' } })
    const login = '/api/portal/auth/login'
    await page.route('**' + path, unauthorized, { times: 1 })
    await page.route('**' + mePath, unauthorized, { times: 1 })
    await page.route('**' + login, route => route.fulfill({ json: owner }), { times: 1 })
    await button(page.locator('#test-result'), 'Обновить').click()
    await button(page, 'Войти').waitFor()
    assert.equal(await page.locator('#result-content').innerHTML(), '')
    assert.doesNotMatch(await page.locator('body').textContent(), /7,4999|Засчитана|Без разбора/)
    assert.deepEqual(await received(path), [{ error: 'Unauthorized' }])
    await checkStorage(page)
    await signIn(page, owner.login)
    await text(page, 'Всего тестов — 3').waitFor()
    assert.ok(await page.locator('#test-result').isHidden())
    await received(list)
}

async function checkPortalAccess(browser) {
    const page = await portalPage(browser)
    const received = observePortal(page)
    const { api, list, attempts, review, feedback, summary, partial } = await portalAccessFixtures(page)
    const panel = page.locator('#test-result')
    const history = button(panel, 'История попыток')
    const questions = button(panel, 'Разбор вопросов')
    const back = button(panel, 'Вернуться к списку')
    await page.goto('http://127.0.0.1:' + server.address().port + '/portal/')
    await feedback.open.click()
    await text(panel, 'Раздел 1').waitFor()
    assert.doesNotMatch(await panel.textContent(), /Баллы|Выполнение|Оценка/)
    await questions.click()
    await text(panel, 'Повторите материал').waitFor()
    const card = panel.getByRole('article')
    assert.deepEqual(await card.locator('dt').allTextContents(), ['Обратная связь'])
    assert.deepEqual(await card.locator('li').allTextContents(), ['Б', 'А', markup])
    assert.doesNotMatch(await page.locator('body').textContent(),
        /Вопрос 1|Ваш ответ|Правильный|Объяснение|Допустимые условия|Неверно|Выбрано верно/)
    const replies = await received(list, feedback.url, feedback.url + review)
    checkAbsentFields(replies, [...solutions, 'score', 'max_score', 'score_percent', 'grade', 'question_number'])
    await checkStorage(page)

    // Между открытием разбора и переходом к истории Admin аннулировал результат.
    api.set(feedback.url + attempts, 404)
    api.set(feedback.url, cancelledResult)
    await history.click()
    await checkMessageOnly(page, 'Результат аннулирован')
    assert.deepEqual(await received(feedback.url + attempts, feedback.url), [
        { error: 'test_result_not_found', field: 'id', message: 'Результат не найден или недоступен' },
        { completion_message: 'Результат аннулирован' }
    ])
    await back.click()
    await feedback.open.press('Enter')
    await checkMessageOnly(page, 'Результат аннулирован')
    assert.doesNotMatch(await page.locator('body').textContent(), /Повторите материал|Выберите один вариант/)
    assert.deepEqual((await received(list, feedback.url))[1], cancelledResult)

    await back.click()
    await summary.open.click()
    await text(panel, 'Итог тестирования').waitFor()
    assert.doesNotMatch(await panel.textContent(), /Разбор вопросов|Разобрать вопросы раздела/)
    await history.click()
    await text(panel, 'Попытка 1 · Засчитана').waitFor()
    await text(panel, '7,4999 из 10').waitFor()
    const totals = await received(list, summary.url, summary.url + attempts)
    checkAbsentFields(totals, [...solutions, 'feedback'])
    await checkExpiredPortal(page, received, summary.url, list)

    await partial.open.click()
    await panel.getByText(/Доступны только сохранённые сведения/).waitFor()
    await questions.click()
    await text(panel, 'Порядок вариантов не сохранился.').waitFor()
    assert.deepEqual(await card.locator('dt').allTextContents(), ['Ваш ответ', 'Правильный ответ'])
    assert.deepEqual(await card.locator('dd').allTextContents(), [imported.answer.option_id, other])
    assert.equal(await panel.locator('select, ol').count(), 0)
    const legacy = await received(partial.url, partial.url + review)
    checkAbsentFields(legacy, ['feedback', 'explanation'])
    await checkStorage(page)

    // Повторное чтение разбора ещё в пути, а вкладку уже открыл другой сотрудник.
    await checkCancelledRead(page, partial.url + '/review', api.get(partial.url + review), async () => {
        await questions.click()
        await text(panel, 'Загружаем результат…').waitFor()
    }, async () => {
        api.set(mePath, { id: crypto.randomUUID(), login: 'petr', fullname: 'Пётр Сидоров' })
        api.set(list, results())
        await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
        await text(page, 'Пётр Сидоров').waitFor()
        await text(page, 'У вас пока нет назначенных тестов.').waitFor()
    })
    await received(list)
    assert.ok(await panel.isHidden())
    assert.equal(await page.locator('#result-content').innerHTML(), '')
    const body = await page.locator('body').innerHTML()
    for (const value of ['Старый тест', imported.content, imported.answer.option_id, other, '7,4999']) {
        assert.ok(!body.includes(value), 'В DOM остались сведения прежнего сотрудника')
    }
    await checkStorage(page)
    await page.close()
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await checkPortal(browser)
    console.log('PASS Firefox Portal — итог, попытки, разбор, возврат к списку, фокус и касания')
    await checkPortalAccess(browser)
    console.log('PASS Firefox Portal — ограничения выдачи, аннулирование, смена сотрудника и очистка данных')
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow' })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', serve)
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    await button(page, 'Результаты').click()
    const row = page.getByRole('row', { name: 'Петров', exact: true })
    await row.click()
    await row.press('Enter')
    await text(page, 'Загрузка результата…').waitFor()
    blocked.resolve()
    await retry(page.getByRole('dialog'))
    const card = page.getByRole('dialog', { name: 'Проверка — Петров' })
    await checkGeneral(page, card)
    await checkProtocol(page, card)
    await checkAttempts(page, card)
    await checkDiagnostic(page)
    await checkAnalyticsLink(browser)
    console.log('PASS Firefox — из аналитики к событию и обновление выборки')
    await checkInvalidation(browser)
    await checkConflict(browser)
    await checkSession(browser, 'admin')
    await checkSession(browser, 'other')
    await checkHistory(browser)
    await checkRelatedResults(browser)
    await checkRelatedTouch(browser)
    assert.deepEqual(errors, [])
    console.log('PASS Firefox — связанные результаты, черновики, фокус и касания')
    console.log('PASS Firefox — карточка результата, связи, попытки, ' +
        'разделы, шесть типов вопросов, история, диагностика, legacy, ' +
        'аннулирование, конфликт, повтор, восстановление сессии и фокуса')
} catch (error) {
    console.error(errors, requests.slice(-5))
    throw error
} finally {
    blocked.resolve()
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
