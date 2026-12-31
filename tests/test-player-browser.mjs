import assert from 'node:assert/strict'
import { assignmentDetail, assignmentRow, runPortalBrowser } from './portal-browser-helpers.mjs'

const employee = { id: crypto.randomUUID(), login: 'anna', fullname: 'Анна Смирнова' }
const row = assignmentRow(1)
const path = '/api/portal/test-assignments'
const attempts = [crypto.randomUUID(), crypto.randomUUID()]
const at = seconds => new Date(Date.parse(row.server_time) + seconds * 1000).toISOString()
const options = (...texts) => texts.map(text => ({ id: crypto.randomUUID(), text }))
const longText = 'Х'.repeat(350)
const questions = [
    {
        type: 'gap_fill', content: 'Дополните фразу <b>как текст</b>\n' + longText,
        hint: 'Первая строка\n<em>Подсказка</em>'
    },
    {
        type: 'multiple_choice', content: 'Выберите один цвет', max_attempts: 2,
        options: options('Красный', 'Зелёный')
    },
    {
        type: 'multiple_response', content: 'Выберите два числа', max_choices: 2,
        options: options('Один', 'Два', 'Три')
    },
    { type: 'numerical_fill_in_blank', content: 'Введите температуру' },
    {
        type: 'match_item', content: 'Составьте пары',
        left: options('Четыре', 'Шесть'), right: options('Чётное', 'Чётное')
    },
    { type: 'order', content: 'Расставьте по порядку', options: options('Бета', 'Альфа', longText) }
].map(question => ({ ...question, item_id: crypto.randomUUID() }))

const text = { text: '  Ответ <b>А</b>\nВторая СТРОКА  ' }
const single = { option_id: questions[1].options[1].id }
const multiple = { option_ids: [questions[2].options[0].id, questions[2].options[2].id] }
const number = { value: -12.375 }
const pairs = { pairs: questions[4].left.map(({ id }, i) => ({
    left_id: id, right_id: questions[4].right[1 - i].id
})) }
const order = { ordered_ids: [1, 0, 2].map(i => questions[5].options[i].id) }
const totals = { score: 4.5, max_score: 6, score_percent: 75, is_passed: false }
const unanswered = { score: 0, max_score: 6, score_percent: 0, is_passed: false }
const read = { action: 'state' }
const start = { action: 'start', expected_revision: 1 }

function receipt(revision, attempt = 1) {
    return {
        revision, assignment_id: row.id, status: 'in_progress', server_time: at(0),
        assignment: {
            attempt_number: attempt, attempt_limit: 2, attempts_remaining: 2 - attempt,
            is_final: false, can_start_next: false
        }
    }
}

// Сервер выдаёт по одному вопросу. Состояния и ожидаемые ответы задаёт
// сценарий независимо от отправленных браузером данных.
function question(revision, n, answers = [], { attempt = 1, ...changes } = {}) {
    const first = n <= 3
    const offset = first ? 0 : 3
    const flags = questions.map((_, i) => Boolean(answers[i]))
    const used = Number(flags[1])
    return {
        ...receipt(revision, attempt), attempt_id: attempts[attempt - 1], test_deadline: at(180),
        state: {
            name: row.test_name, section_name: first ? 'Вводная часть' : 'Задания',
            section_instructions: 'Прочитайте вопрос\n<i>внимательно</i>',
            section_number: first ? 1 : 2, sections_count: 2, position: n - offset,
            question_number: n, questions_count: questions.length, answered_count: flags.filter(Boolean).length,
            section_answered: flags.slice(offset, offset + 3), question: questions[n - 1],
            answer: answers[n - 1] ?? null,
            display: { show_section_name: true, show_question_number: true, show_progress: true, show_timer: true },
            navigation: {
                mode: first ? 'free' : 'sequential', allow_back: first, allow_skip: false, show_question_map: true
            },
            ...(n === 2 && { attempts_used: used, attempts_remaining: 2 - used, answer_locked: false }),
            ...changes
        }
    }
}

function result(revision, { attempt = 1, seconds = 0, scores, final, startBefore } = {}) {
    const data = receipt(revision, attempt)
    data.server_time = at(seconds)
    data.result = { completion_message: 'Готово!\n<b>Спасибо</b>', ...scores }
    if (scores) data.credited_result = { attempt_number: attempt, ...scores }
    if (final) {
        data.status = 'completed'
        Object.assign(data.assignment, { is_final: true, attempts_remaining: 0 })
    } else if (startBefore) {
        Object.assign(data.assignment, { can_start_next: true, start_before: startBefore })
    } else {
        data.assignment.next_attempt_at = at(seconds + 60)
    }
    return data
}

function write(action, revision, n, answer, target = {}) {
    return {
        action, expected_revision: revision, attempt_id: attempts[0],
        item_id: questions[n - 1].item_id, answer, ...target
    }
}

function mockAPI() {
    const queue = []
    const requests = new Set()
    const api = {
        user: null, row: { ...row }, revision: 1, bodies: [],
        expect(command, response, replayed = false) {
            queue.push({ command, response, replayed })
        },
        done() {
            assert.deepEqual(queue.map(step => step.command), [], 'Не все команды получены')
        }
    }

    async function play(route) {
        const body = route.request().postData()
        const { request_id, ...command } = JSON.parse(body)
        const step = queue.shift()
        assert.ok(step, 'Лишняя команда ' + command.action)
        assert.deepEqual(command, step.command)
        if (command.action === 'state') {
            assert.equal(request_id, undefined)
        } else if (step.replayed) {
            assert.equal(body, api.bodies.at(-1), 'Повтор должен сохранить исходное тело, включая UUID')
        } else {
            assert.match(request_id, /^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/)
            assert.ok(!requests.has(request_id), 'Новая команда требует нового UUID')
            requests.add(request_id)
        }
        api.bodies.push(body)
        const response = await step.response
        if (response === 'lost') return route.abort()
        if (typeof response === 'number') {
            if (response === 401) api.user = null
            return route.fulfill({ status: response, json: { message: 'Служебная информация' } })
        }
        const json = { ...response }
        if (command.action !== 'state') {
            json.request_id = request_id
            json.accepted_revision = command.expected_revision + 1
            json.replayed = step.replayed
            if (command.action !== 'finalize') json.accepted_attempt_id = command.attempt_id ?? json.attempt_id
        }
        return route.fulfill({ json })
    }

    api.serve = async route => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        const method = request.method()
        if (method === 'POST' && pathname === '/api/portal/auth/login') {
            assert.equal(request.postDataJSON().login, employee.login)
            api.user = employee
            return route.fulfill({ json: api.user })
        }
        if (method === 'GET' && pathname === '/api/portal/auth/me') {
            return route.fulfill({ status: api.user ? 200 : 401, json: api.user ?? {} })
        }
        assert.ok(api.user, 'Запрос до входа сотрудника')
        if (method === 'GET' && pathname === path) {
            assert.equal(searchParams.get('offset'), '0')
            assert.equal(searchParams.get('limit'), '10')
            const items = api.user === employee ? [api.row] : []
            return route.fulfill({ json: { total: items.length, items } })
        }
        assert.equal(api.user, employee)
        if (method === 'GET' && pathname === path + '/' + row.id) {
            const detail = assignmentDetail(api.row)
            detail.revision = api.revision
            detail.instruction.questions_count = questions.length
            return route.fulfill({ json: detail })
        }
        assert.equal(method, 'POST')
        assert.equal(pathname, path + '/' + row.id + '/play')
        return play(route)
    }
    return api
}

const button = (scope, name) => scope.getByRole('button', { name, exact: true })
const heading = (scope, name) => scope.getByRole('heading', { name, exact: true })
const editor = view => view.getByRole('textbox', { name: 'Текстовый ответ' })

async function focused(locator) {
    await locator.waitFor()
    assert.ok(await locator.evaluate(el => document.activeElement === el), 'Потерян фокус ' + locator)
}

async function fits(view) {
    const sizes = await view.evaluate(el => ({
        width: el.offsetWidth, height: el.offsetHeight, viewport: [innerWidth, innerHeight],
        extra: el.scrollWidth - el.clientWidth, page: document.documentElement.scrollWidth
    }))
    assert.deepEqual([sizes.width, sizes.height], sizes.viewport)
    assert.equal(sizes.extra, 0)
    assert.ok(sizes.page <= sizes.width)
}

async function run(browser, base, name, check, { touch = false, clock = false, due = 420 } = {}) {
    const page = await browser.newPage(touch ? { hasTouch: true, viewport: { width: 320, height: 640 } } : {})
    const api = mockAPI()
    api.row.due_at = at(due)
    const errors = []
    page.setDefaultTimeout(5000)
    page.on('pageerror', error => errors.push(error))
    await page.route('**/api/**', route => api.serve(route).catch(error => {
        errors.push(error)
        return route.abort()
    }))
    try {
        if (clock) {
            await page.clock.install({ time: new Date(at(0)) })
            await page.clock.pauseAt(new Date(at(10)))
        }
        await page.goto(base + '/portal/')
        await page.getByLabel('Логин', { exact: true }).fill(employee.login)
        await page.getByLabel('Пароль', { exact: true }).fill('valid-password-123')
        await button(page, 'Войти').press('Enter')
        await heading(page, employee.fullname).waitFor()
        await heading(page, 'Мои тесты').waitFor()
        const card = page.getByRole('article', { name: row.test_name })
        await card.getByText('Доступен', { exact: true }).waitFor()
        await button(card, 'Открыть инструкцию').press('Enter')
        await button(page, 'Начать тест').waitFor()
        await focused(heading(page, 'Инструкция'))
        await page.getByText('Первая строка\n<b>Вторая строка</b>').waitFor()
        assert.equal(await page.locator('#tests-content b').count(), 0)
        assert.deepEqual(api.bodies, [])
        const view = page.getByRole('dialog', { name: row.test_name })
        const confirm = page.locator('#player-confirm')
        await check({ page, api, view, confirm })
        api.done()
        assert.deepEqual(errors, [])
        console.log('PASS Firefox Portal: ' + name)
    } catch (error) {
        throw errors[0] ?? error
    } finally {
        await page.close()
    }
}

async function begin({ api, page, view }, initial = question(2, 1)) {
    api.expect(start, initial)
    await button(page, 'Начать тест').press('Enter')
    await focused(view.locator('h3'))
    assert.equal(await view.locator('h3').textContent(), questions[0].content)
    await fits(view)
}

async function rapidNavigation(ctx) {
    const { api, view } = ctx
    await begin(ctx)
    await editor(view).fill(text.text)
    api.expect(write('move', 2, 1, text, { position: 2 }), question(3, 2, [text]))
    // Chrome может продолжить счётчик касаний на другой кнопке.
    // Повторное событие до подтверждения не должно создавать второй запрос.
    await button(view, 'Позиция 2, без ответа').evaluate(node => {
        for (const detail of [2, 3]) node.dispatchEvent(new MouseEvent('click', { detail, bubbles: true }))
    })
    await heading(view, questions[1].content).waitFor()
    assert.deepEqual(api.bodies.map(body => JSON.parse(body).action), ['start', 'move'])
}

async function editors(ctx) {
    const { api, page, view, confirm } = ctx
    await begin(ctx)
    const field = editor(view)
    await page.keyboard.press('Tab')
    await focused(field)
    const hint = view.getByText('Подсказка', { exact: true })
    await hint.press('Enter')
    const hintText = view.locator('details p')
    await hintText.waitFor()
    assert.equal(await hintText.textContent(), questions[0].hint)
    assert.equal(await view.locator('b, i, em').count(), 0)
    assert.equal(await view.locator('h3').evaluate(el => getComputedStyle(el).whiteSpace), 'pre-wrap')
    await fits(view)
    const map = view.getByRole('group', { name: 'Карта вопросов' })
    const next = button(view, 'Далее')
    assert.ok(await next.isDisabled())
    assert.equal(await map.locator('button:enabled').count(), 0)
    await field.fill(text.text)
    assert.ok(await button(map, 'Позиция 3, без ответа').isDisabled())
    assert.equal(await button(view, 'Пропустить').count(), 0)

    await page.keyboard.press('Escape')
    await focused(button(confirm, 'Отмена'))
    await confirm.getByText(/Неотправленные изменения ответа будут потеряны/).waitFor()
    await page.keyboard.press('Escape')
    await confirm.waitFor({ state: 'hidden' })
    await focused(field)
    assert.equal(await field.inputValue(), text.text)
    assert.equal(api.bodies.length, 1)

    const answers = [text]
    api.expect(write('move', 2, 1, text, { position: 2 }), question(3, 2, answers))
    await button(map, 'Позиция 2, без ответа').tap()
    const red = view.getByRole('radio', { name: 'Красный' })
    const green = view.getByRole('radio', { name: 'Зелёный' })
    await red.waitFor()
    await view.getByText('Ответ сохранён.').waitFor()
    assert.equal(await button(map, 'Позиция 2, текущая, без ответа').getAttribute('aria-current'), 'step')
    assert.equal(await view.getByRole('progressbar').getAttribute('value'), '1')
    await red.press('Space')
    assert.ok(await next.isDisabled())
    const submit = button(view, 'Ответить')
    const first = { option_id: questions[1].options[0].id }
    api.expect(write('attempt', 3, 2, first), question(4, 2, [text, first]))
    await submit.tap()
    await view.getByText(/Отправлено ответов — 1 из 2/).waitFor()
    assert.ok(await red.isChecked())
    // Второе касание может попасть уже в заново созданную кнопку с detail=1.
    await submit.tap({ force: true })
    assert.ok(await submit.isDisabled())
    await green.tap()
    assert.ok(await submit.isEnabled())
    await red.tap()
    assert.ok(await submit.isDisabled())
    await green.tap()
    await next.tap()
    await confirm.getByText(/Неотправленные изменения ответа/).waitFor()
    await button(confirm, 'Отмена').tap()
    await focused(next)
    answers.push(single)
    api.expect(write('attempt', 4, 2, single), question(5, 2, answers, {
        attempts_used: 2, attempts_remaining: 0, answer_locked: true
    }))
    await submit.press('Enter')
    await view.getByText('Ответ изменить нельзя.').waitFor()
    assert.ok(await green.isChecked())
    assert.ok(await green.isDisabled())
    assert.ok(await submit.isDisabled())
    api.expect(write('move', 5, 2, null, { position: 1 }), question(6, 1, answers))
    await button(map, 'Позиция 1, есть ответ').tap()
    assert.equal(await field.inputValue(), text.text)
    await field.fill('Локальный черновик')
    Object.assign(api.row, {
        status: 'in_progress', availability: 'in_progress', attempts_started: 1,
        attempts_remaining: 1, can_start: false, can_continue: true
    })
    api.revision = 6
    await page.keyboard.press('Escape')
    await button(confirm, 'Выйти из теста').tap()
    const open = button(page, 'Открыть инструкцию')
    await focused(open)
    await page.getByText('В процессе', { exact: true }).waitFor()
    assert.equal(await page.locator('#test-player').textContent(), '')
    await open.tap()
    api.expect(read, question(6, 1, answers))
    await button(page, 'Продолжить тест').tap()
    assert.equal(await field.inputValue(), text.text)
    assert.ok(await hintText.isHidden())
    api.expect(write('move', 6, 1, text, { position: 3 }), question(7, 3, answers))
    await button(map, 'Позиция 3, без ответа').tap()
    const choice = name => view.getByRole('checkbox', { name })
    await choice('Один').tap()
    await choice('Три').tap()
    assert.ok(await choice('Два').isDisabled())
    await button(view, 'Очистить ответ').press('Enter')
    await focused(choice('Один'))
    assert.ok(await choice('Два').isEnabled())
    await page.keyboard.press('Space')
    await choice('Три').tap()
    const section = button(view, 'Завершить раздел')
    await section.tap()
    await confirm.getByText(/Вернуться к этому разделу будет нельзя/).waitFor()
    answers.push(multiple)
    api.expect(write('move', 7, 3, multiple, { next_section: true }), question(8, 4, answers))
    await button(confirm, 'Завершить раздел').tap()
    await heading(view, 'Задания').waitFor()
    const decimal = view.getByRole('textbox', { name: 'Числовой ответ' })
    await decimal.fill('-12,3750001')
    await next.tap()
    await view.getByRole('alert').getByText(/Введите число/).waitFor()
    await focused(view.getByRole('alert'))
    assert.equal(await decimal.inputValue(), '-12,3750001')
    await decimal.fill('-12,375')
    assert.equal(await map.locator('button:enabled').count(), 0)
    answers.push(number)
    api.expect(write('move', 8, 4, number, { position: 2 }), question(9, 5, answers))
    await next.tap()
    const left = view.getByRole('combobox', { name: 'Четыре' })
    const right = view.getByRole('combobox', { name: 'Шесть' })
    await left.selectOption({ label: '2. Чётное' })
    assert.ok(await right.getByRole('option', { name: '2. Чётное' }).isDisabled())
    assert.equal(await button(view, 'Назад').count(), 0)
    await next.tap()
    await view.getByText('Составьте все пары.').waitFor()
    await right.selectOption({ label: '1. Чётное' })
    await fits(view)
    answers.push(pairs)
    api.expect(write('move', 9, 5, pairs, { position: 3 }), question(10, 6, answers))
    await next.tap()
    const down = button(view, 'Переместить вниз «Бета»')
    const up = button(view, 'Переместить вверх «Бета»')
    const accept = choice('Подтверждаю порядок')
    await accept.tap()
    await down.press('Enter')
    assert.ok(!await accept.isChecked())
    await up.tap()
    await down.tap()
    await view.getByText('Позиция 2 из 3. Подтвердите порядок.').waitFor()
    await fits(view)
    const finish = button(view, 'Завершить попытку')
    await finish.tap()
    await view.getByText('Подтвердите порядок элементов.').waitFor()
    await accept.tap()
    await finish.press('Enter')
    await focused(button(confirm, 'Отмена'))
    await confirm.getByText('Вернуться к вопросам будет нельзя.').waitFor()
    api.expect(write('finish', 10, 6, order), result(11, { scores: totals }))
    await button(confirm, 'Завершить попытку').tap()
    await focused(heading(view, 'Попытка завершена'))
    assert.equal(await view.locator('b').count(), 0)
    await view.getByText('Готово!\n<b>Спасибо</b>').waitFor()
    await view.getByText('4,5 из 6').waitFor()
    await view.getByText('75,00 %').waitFor()
    await fits(view)

    const finalize = button(view, 'Завершить назначение')
    await finalize.press('Enter')
    await confirm.getByText(/отказаться от всех оставшихся попыток/).waitFor()
    await page.keyboard.press('Escape')
    await confirm.waitFor({ state: 'hidden' })
    await focused(finalize)
    await finalize.tap()
    api.expect({ action: 'finalize', expected_revision: 11 }, result(12, { final: true, scores: totals }))
    await button(confirm, 'Завершить назначение').tap()
    await focused(heading(view, 'Назначение завершено'))
    await heading(view, 'Засчитана попытка 1').waitFor()
    assert.equal(await finalize.count(), 0)
    const check = Promise.withResolvers()
    api.expect(read, check.promise)
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await view.getByText('Сверяем состояние теста…').waitFor()
    assert.doesNotMatch(await view.textContent(), /Баллы|Засчитана|4,5 из 6|75,00 %/)
    check.resolve({ ...result(13, { final: true }), result: { completion_message: 'Результат аннулирован' } })
    await view.getByText('Результат аннулирован').waitFor()
    assert.doesNotMatch(await view.textContent(), /Баллы|Засчитана|4,5 из 6|75,00 %/)
    Object.assign(api.row, {
        status: 'completed', availability: 'completed', attempts_remaining: 0, can_continue: false
    })
    await button(view, 'Вернуться к списку').tap()
    await page.getByText('Завершён', { exact: true }).waitFor()
    await focused(heading(page, 'Мои тесты'))
    assert.equal(await open.count(), 0)
}

function timed(seconds) {
    const expired = seconds >= 5
    const data = question(expired ? 3 : 2, 1, [], {
        time_expired: expired, answer_locked: expired, section_expired: [expired, false, false]
    })
    return {
        ...data, server_time: at(seconds),
        section_deadline: at(45), question_deadline: at(5)
    }
}

async function timers(ctx) {
    const { api, view, page, confirm } = ctx
    const advance = ms => page.clock.fastForward(ms)
    await begin(ctx, timed(0))
    const timer = view.getByRole('timer', { name: 'Осталось времени' })
    assert.equal(await timer.getAttribute('aria-live'), null)
    assert.deepEqual(await timer.locator('span').allTextContents(), ['Тест 03:00', 'Раздел 00:45', 'Вопрос 00:05'])
    const field = editor(view)
    await field.fill(text.text)
    await advance(1000)
    await timer.getByText('Вопрос 00:04').waitFor()
    await focused(field)
    await advance(3999)
    assert.equal(api.bodies.length, 1)
    api.expect(read, timed(5))
    await advance(1)
    await view.getByText('Время ответа истекло.').waitFor()
    assert.ok(await field.isDisabled())
    assert.equal(await field.inputValue(), '')
    assert.ok(await button(view, 'Позиция 1, текущая, без ответа, время истекло').isDisabled())
    assert.ok(await button(view, 'Далее').isEnabled())
    api.expect(read, { ...question(4, 4), server_time: at(45) })
    await advance(40000)
    await heading(view, questions[3].content).waitFor()
    assert.deepEqual(await timer.locator('span').allTextContents(), ['Тест 02:15'])
    await view.getByRole('textbox').fill('-0,5')
    await page.keyboard.press('Escape')
    await confirm.waitFor()
    api.expect(read, result(5, { seconds: 180, scores: unanswered }))
    await advance(135000)
    await confirm.waitFor({ state: 'hidden' })
    await heading(view, 'Ожидание следующей попытки').waitFor()
    await timer.getByText('До следующей попытки 01:00').waitFor()
    const repeat = button(view, 'Повторить попытку')
    assert.equal(await repeat.count(), 0)
    api.expect(read, result(5, { seconds: 240, scores: unanswered, startBefore: api.row.due_at }))
    await advance(60000)
    await timer.getByText('На запуск осталось 03:00').waitFor()
    await repeat.press('Enter')
    await confirm.getByText(/Результат может ухудшиться/).waitFor()
    await button(confirm, 'Отмена').press('Enter')
    await focused(repeat)
    assert.equal(api.bodies.length, 5)
    await repeat.click()
    const second = question(6, 1, [], {
        attempt: 2, time_expired: false, answer_locked: false, section_expired: [false, false, false]
    })
    api.expect({ action: 'next_attempt', expected_revision: 5 }, {
        ...second, server_time: at(240), test_deadline: at(420), section_deadline: at(285), question_deadline: at(245)
    })
    await button(confirm, 'Повторить попытку').press('Enter')
    await view.getByText('Попытка 2 из 2').waitFor()
    assert.equal(await field.inputValue(), '')
    assert.equal(await view.locator('details[open]').count(), 0)
    assert.deepEqual(await timer.locator('span').allTextContents(), ['Тест 03:00', 'Раздел 00:45', 'Вопрос 00:05'])
    api.expect(read, result(7, { seconds: 420, attempt: 2, final: true, scores: unanswered }))
    await advance(180000)
    await heading(view, 'Назначение завершено').waitFor()
    await heading(view, 'Засчитана попытка 2').waitFor()
    await advance(180000)
    assert.deepEqual(api.bodies.map(body => JSON.parse(body).action),
        ['start', 'state', 'state', 'state', 'state', 'next_attempt', 'state'])
}

async function synchronize(ctx) {
    const { api, page, view, confirm } = ctx
    await page.setViewportSize({ width: 480, height: 280 })
    const hidden = (revision, n, answers) => {
        const data = question(revision, n, answers)
        data.state.display.show_timer = false
        data.state.navigation = { mode: 'free', allow_back: false, allow_skip: true, show_question_map: false }
        return data
    }
    const initial = hidden(2, 1)
    await begin(ctx, initial)
    const field = editor(view)
    await field.fill(text.text)
    await field.press('ArrowLeft')
    api.expect(read, 503)
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    const retry = button(view, 'Повторить запрос')
    await focused(retry)
    assert.ok(await field.isDisabled())
    api.expect(read, initial)
    await retry.press('Enter')
    await view.locator('fieldset:enabled').waitFor()
    await focused(field)
    assert.equal(await field.inputValue(), text.text)
    assert.equal(await field.evaluate(el => el.selectionStart), text.text.length - 1)
    assert.ok(await field.evaluate(el => {
        const rect = el.getBoundingClientRect()
        return rect.bottom > 0 && rect.top < innerHeight
    }), 'После повтора поле ввода должно быть видно')
    assert.equal(await view.getByRole('timer').count(), 0)
    assert.equal(await view.getByRole('group', { name: 'Карта вопросов' }).count(), 0)
    const select = view.getByRole('combobox', { name: 'Перейти к вопросу' })
    await select.press('End')
    await confirm.getByText(/Вопросов без ответа — 1. Вернуться к ним будет нельзя/).waitFor()
    await page.keyboard.press('Escape')
    await confirm.waitFor({ state: 'hidden' })
    await focused(select)
    assert.equal(await select.inputValue(), '')
    await select.selectOption('3')
    api.expect(write('move', 2, 1, text, { position: 3 }), hidden(3, 3, [text]))
    await button(confirm, 'Перейти').press('Enter')
    await heading(view, questions[2].content).waitFor()
    assert.ok(await select.isDisabled())
    assert.equal(await button(view, 'Назад').count(), 0)
    api.expect(read, result(4, { seconds: 180, final: true }))
    await page.clock.fastForward(180000)
    await heading(view, 'Назначение завершено').waitFor()
    await view.getByText('Готово!\n<b>Спасибо</b>').waitFor()
    assert.doesNotMatch(await view.textContent(), /Баллы|Засчитана|Тест (не )?пройден/)
}

async function answerConflict({ api, view, page }) {
    const protectedInput = () => page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
    })
    assert.equal(await protectedInput(), false)
    // Потеряно подтверждение запуска. Ответа ещё нет, но нужно сохранить request_id.
    api.expect(start, 'lost')
    await button(page, 'Начать тест').press('Enter')
    await button(page, 'Повторить запрос').waitFor()
    assert.equal(await protectedInput(), true)
    api.expect(start, question(2, 1), true)
    await button(page, 'Повторить запрос').press('Enter')
    const field = editor(view)
    await field.waitFor()
    assert.equal(await protectedInput(), false)

    await field.fill('черновик')
    assert.equal(await protectedInput(), true)
    api.expect(read, question(4, 1, [text]))
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    const keep = button(view, 'Оставить черновик')
    await focused(keep)
    await view.getByText(/Ответ изменён в другой вкладке/).waitFor()
    assert.ok(await field.isDisabled())
    assert.equal(await field.inputValue(), 'черновик')
    assert.ok(await view.locator('nav').evaluate(el => el.inert))
    await fits(view)
    await button(view, 'Загрузить сохранённый ответ').press('Enter')
    assert.equal(await field.inputValue(), text.text)
    assert.equal(await protectedInput(), false)

    await field.fill('новый черновик')
    api.expect(read, question(6, 1, [{ text: 'другая правка' }]))
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await focused(keep)
    await keep.press('Enter')
    assert.equal(await field.inputValue(), 'новый черновик')
    assert.equal(await protectedInput(), true)
    assert.deepEqual(api.bodies.slice(2).map(body => JSON.parse(body)), [read, read])
    const draft = { text: 'новый черновик' }
    api.expect(write('move', 6, 1, draft, { position: 2 }), question(7, 2, [draft]))
    await button(view, 'Далее').press('Enter')
    await heading(view, questions[1].content).waitFor()
    assert.equal(await protectedInput(), false)
}

async function recovery(ctx) {
    const { api, view, page } = ctx
    await begin(ctx)
    const field = editor(view)
    const next = button(view, 'Далее')
    const retry = button(view, 'Повторить запрос')
    const alert = view.getByRole('alert')
    const oversized = { text: longText }
    await field.fill(oversized.text)
    api.expect(write('move', 2, 1, oversized, { position: 2 }), 413)
    await next.click()
    await alert.getByText(/Слишком большой ответ/).waitFor()
    await focused(alert)
    assert.equal(await field.inputValue(), oversized.text)
    assert.ok(await field.isEnabled())
    assert.ok(await retry.isHidden())
    await field.fill(text.text)
    api.expect(write('move', 2, 1, text, { position: 2 }), 409)
    api.expect(read, question(3, 1))
    await next.click()
    await alert.getByText('Состояние назначения изменилось.').waitFor()
    assert.equal(await field.inputValue(), text.text)
    assert.equal(api.bodies.length, 4)
    assert.ok(await retry.isHidden())

    // До явного повтора не должны уйти ни state, ни новая запись.
    const move = write('move', 3, 1, text, { position: 2 })
    api.expect(move, 'lost')
    await next.click()
    await focused(retry)
    await view.getByText('Подтверждение не получено. Повторите запрос.').waitFor()
    assert.equal(await field.inputValue(), text.text)
    assert.ok(await field.isDisabled())
    assert.ok(await view.locator('nav').evaluate(el => el.inert))
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    // Обрыв ответа проверки сессии не должен уничтожить команду без подтверждения.
    await page.route('**/api/portal/auth/me', route => route.fulfill({
        status: 200, contentType: 'application/json', body: '{"id":'
    }), { times: 1 })
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    const check = button(page, 'Повторить проверку')
    await check.waitFor()
    assert.ok(await view.isHidden())
    assert.ok(await page.locator('#profile').isHidden())
    await check.click()
    await focused(retry)
    assert.equal(await field.inputValue(), text.text)
    assert.equal(api.bodies.length, 5)
    api.expect(move, 503, true)
    await retry.press('Enter')
    await alert.getByText(/Сервис временно недоступен/).waitFor()
    await focused(retry)
    assert.doesNotMatch(await view.textContent(), /Служебная информация/)
    api.expect(move, question(4, 2, [text]), true)
    await retry.click()
    await heading(view, questions[1].content).waitFor()
    await view.getByText('Ответ сохранён.').waitFor()
    assert.equal(new Set(api.bodies.slice(4)).size, 1)

    // Конфликт со второй вкладкой и обрыв сверки. Повторить можно только state.
    await view.getByRole('radio', { name: 'Зелёный' }).check()
    api.expect(write('attempt', 4, 2, single), 409)
    api.expect(read, 503)
    await button(view, 'Ответить').click()
    await view.getByText('Нужно сверить состояние теста.').waitFor()
    await focused(retry)
    api.expect(read, question(6, 3, [text, single]))
    await retry.click()
    await heading(view, questions[2].content).waitFor()
    assert.equal(await view.getByRole('radio').count(), 0)
    assert.equal(await view.locator('input:checked').count(), 0)
    assert.deepEqual(api.bodies.slice(-2).map(body => JSON.parse(body)), [read, read])
}

async function cleared(page) {
    assert.equal(await page.locator('dialog[open], dialog > *, #tests-content > *').count(), 0)
    assert.doesNotMatch(await page.locator('body').textContent(), /Дополните фразу|Вторая СТРОКА|Служебная информация/)
    assert.deepEqual(await page.evaluate(() => [localStorage.length, sessionStorage.length]), [0, 0])
}

async function access(ctx, status) {
    const { api, view, page } = ctx
    await begin(ctx, timed(0))
    await editor(view).fill(text.text)
    api.expect(write('move', 2, 1, text, { position: 2 }), status)
    await button(view, 'Далее').click()
    if (status === 401) {
        await button(page, 'Войти').waitFor()
        assert.ok(await page.locator('#profile').isHidden())
    } else {
        const message = status === 403 ? 'Нет доступа к тестированию.' : 'Назначение не найдено.'
        await page.getByRole('alert').getByText(message).waitFor()
        await button(page, 'Обновить').waitFor()
    }
    await cleared(page)
    await page.clock.fastForward(180000)
    assert.equal(api.bodies.length, 2)
}

async function changeEmployee(ctx) {
    const { api, view, page, confirm } = ctx
    await begin(ctx, timed(0))
    const field = editor(view)
    await field.fill(text.text)
    assert.deepEqual(await page.evaluate(() => [localStorage.length, sessionStorage.length]), [0, 0])
    const delayed = Promise.withResolvers()
    api.expect(write('move', 2, 1, text, { position: 2 }), delayed.promise)
    const sent = page.waitForRequest(request => request.url().endsWith('/play'))
    await button(view, 'Далее').click()
    const pending = await sent
    await view.getByText('Получаем подтверждение…').waitFor()
    assert.ok(await field.isDisabled())
    await page.keyboard.press('Escape')
    assert.ok(await confirm.isHidden())
    assert.ok(await view.isVisible())
    api.user = { id: crypto.randomUUID(), login: 'petr', fullname: 'Пётр Сидоров' }
    const aborted = page.waitForEvent('requestfailed', request => request === pending)
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await heading(page, api.user.fullname).waitFor()
    await page.getByText('У вас пока нет назначенных тестов.').waitFor()
    await cleared(page)
    delayed.resolve(question(3, 2, [text]))
    await aborted
    await page.clock.fastForward(180000)
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await cleared(page)
    assert.equal(api.bodies.length, 2)
}

async function repeatedReturn(ctx) {
    const { api, view, page } = ctx
    await begin(ctx)
    await editor(view).fill(text.text)
    api.expect(write('move', 2, 1, text, { position: 2 }), 'lost')
    await button(view, 'Далее').click()
    await focused(button(view, 'Повторить запрос'))

    // Первый ответ уже подготовлен для прежнего сотрудника, но ещё не доставлен.
    const delayed = Promise.withResolvers()
    await page.route('**/api/portal/auth/me', async route => {
        await delayed.promise
        await route.fulfill({ json: employee })
    }, { times: 1 })
    const first = page.waitForRequest('**/api/portal/auth/me')
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await first
    assert.ok(await view.isHidden())
    api.user = { id: crypto.randomUUID(), login: 'petr', fullname: 'Пётр Сидоров' }
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    delayed.resolve()

    await page.locator('#profile').waitFor()
    assert.equal(await page.locator('#fullname').textContent(), api.user.fullname)
    await page.getByText('У вас пока нет назначенных тестов.').waitFor()
    await cleared(page)
    assert.equal(api.bodies.length, 2)
}

async function checkSession(ctx) {
    const { api, view, page, confirm } = ctx
    await page.setViewportSize({ width: 420, height: 380 })
    await begin(ctx)
    const field = editor(view)
    await field.fill(text.text)
    await field.press('ArrowLeft')
    await field.scrollIntoViewIfNeeded()
    const scroll = await view.evaluate(el => el.scrollTop)
    assert.ok(scroll > 0)
    await page.keyboard.press('Escape')
    await focused(button(confirm, 'Отмена'))
    const retry = button(page, 'Повторить проверку')
    const refresh = () => page.evaluate(() => window.dispatchEvent(new Event('focus')))
    const hidden = async () => {
        assert.ok(await page.locator('#profile').isHidden())
        assert.equal(await page.locator('dialog[open], dialog > *').count(), 0)
    }
    const check = Promise.withResolvers()
    await page.route('**/api/portal/auth/me', async route => {
        await check.promise
        await route.fulfill({ status: 503, json: {} })
    }, { times: 1 })
    await refresh()
    await hidden()
    check.resolve()
    await retry.waitFor()
    await hidden()
    assert.equal(api.bodies.length, 1)

    api.expect(read, question(2, 1))
    await retry.click()
    await view.locator('fieldset:enabled').waitFor()
    await focused(field)
    assert.equal(await field.inputValue(), text.text)
    assert.equal(await field.evaluate(el => el.selectionStart), text.text.length - 1)
    assert.equal(await view.evaluate(el => el.scrollTop), scroll)
    assert.ok(await confirm.isHidden())

    // Запоздалый state не должен снова открыть диалог при недоступной проверке сессии.
    const delayed = Promise.withResolvers()
    api.expect(read, delayed.promise)
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await view.getByText('Сверяем состояние теста…').waitFor()
    api.user = { id: crypto.randomUUID(), login: 'petr', fullname: 'Пётр Сидоров' }
    await page.route('**/api/portal/auth/me', route => route.fulfill({ status: 503, json: {} }), { times: 1 })
    await refresh()
    await retry.waitFor()
    const response = page.waitForResponse(r => r.url().endsWith('/play'))
    delayed.resolve(question(3, 2, [text]))
    await (await response).finished()
    await hidden()
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await heading(page, api.user.fullname).waitFor()
    await page.getByText('У вас пока нет назначенных тестов.').waitFor()
    await cleared(page)
}

await runPortalBrowser(async (browser, base) => {
    await run(browser, base, 'быстрый переход по карте без повторной отправки', rapidNavigation, { touch: true })
    await run(browser, base, 'шесть редакторов, карта, выход и продолжение, клавиатура и касания', editors, { touch: true })
    await run(browser, base, 'три таймера, интервал, повторный запуск и зачёт', timers, { clock: true })
    await run(browser, base, 'возврат к вводу, список переходов, скрытые таймеры и сводка', synchronize,
        { clock: true, due: 180 })
    await run(browser, base, 'выбор ответа при конфликте вкладок и защита перед уходом', answerConflict, { touch: true })
    await run(browser, base, '413, конфликт редакции, потеря подтверждения, 503 и повтор', recovery)
    for (const status of [401, 403, 404]) {
        await run(browser, base, 'очистка проигрывателя после HTTP ' + status, ctx => access(ctx, status), { clock: true })
    }
    await run(browser, base, 'смена сотрудника во время записи', changeEmployee, { clock: true })
    await run(browser, base, 'повторный возврат на вкладку при смене сотрудника', repeatedReturn)
    await run(browser, base, 'проверка сессии, HTTP 503, восстановление ввода и смена сотрудника', checkSession)
})
