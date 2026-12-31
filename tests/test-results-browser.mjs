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
    now,
    operation,
    other,
    part,
    question,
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
const credited = { ...attempt, attempt_number: 51 }
const unopened = {
    ...part, section_id: other, section_number: 2, name: 'Практика',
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
const previous = Array.from({ length: 49 }, (_, i) => ({
    ...last, id: crypto.randomUUID(), attempt_number: i + 2
}))
const attempts = [legacy, ...previous, credited, timed]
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
    [list + '/' + diagnostic.id + '/attempts/' + first, {
        ...attempt, assignment_id: diagnostic.id, is_passed: null,
        sections: [{ ...part, passing_percent: null, is_passed: null }]
    }],
    ['/api/admin/collaborators/' + employee, employeeCard],
    ['/api/admin/tests/' + testId, currentTest],
    [assignmentPath, assignment],
    [assignmentPath + '/history', results(history)]
])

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
    if (pathname === attemptsPath) {
        const start = Number(searchParams.get('offset'))
        const size = Number(searchParams.get('limit'))
        const items = attempts.slice(start, start + size)
        return route.fulfill({ json: { items, total: attempts.length } })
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
    await text(card, 'Раздел 2. Практика').waitFor()
    const questions = attemptsPath + '/' + second + '/questions?limit=50&offset=0'
    assert.ok(requests.includes(questions + '&section_id=' + other))
    await go('К результатам разделов')
    assert.equal(await practice.getAttribute('aria-current'), 'true')
    await go('К протоколу попытки')
    await text(card, 'Вопросов в протоколе — 2').waitFor()
    assert.ok(requests.includes(questions))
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
    await checkAttempts(page, card)
    await checkDiagnostic(page)
    assert.deepEqual(errors, [])
    console.log('PASS Firefox — карточка результата, связи, попытки, ' +
        'разделы, переход в протокол, диагностика, legacy и ошибки')
} catch (error) {
    console.error(errors, requests.slice(-5))
    throw error
} finally {
    blocked.resolve()
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
