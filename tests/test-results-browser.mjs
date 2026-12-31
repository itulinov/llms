import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { server } from './admin-browser-server.mjs'
import { savedTest } from './test-publication-fixtures.mjs'
import {
    admin,
    attempt,
    attemptsPath,
    base,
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
    protocolEvents,
    protocolQuestions,
    question,
    questionsPath,
    reason,
    saved,
    second,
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
    await checkProtocolPages(card)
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

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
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
    assert.deepEqual(errors, [])
    console.log('PASS Firefox — карточка результата, связи, попытки, ' +
        'разделы, шесть типов вопросов, история, диагностика, legacy и ошибки')
} catch (error) {
    console.error(errors, requests.slice(-5))
    throw error
} finally {
    blocked.resolve()
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
