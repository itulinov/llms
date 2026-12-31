import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { server } from './admin-browser-server.mjs'
import { savedTest } from './test-publication-fixtures.mjs'

const user = { id: crypto.randomUUID(), login: 'admin', role: 'admin' }
const root = '/api/admin/tests'
const options = [
    { id: 'a', text: 'Четыре' }, { id: 'b', text: 'Пять' },
    { id: 'c', text: 'Шесть' }
]
const questions = [
    { type: 'multiple_choice', content: 'Два плюс два', options },
    {
        type: 'multiple_response', content: 'Чётные числа',
        max_choices: 2, options
    },
    { type: 'gap_fill', content: 'Название числа' },
    { type: 'numerical_fill_in_blank', content: 'Половина единицы' },
    {
        type: 'match_item', content: 'Соедините пары',
        left: [{ id: 'x', text: 'Три' }, { id: 'y', text: 'Семь' }],
        right: [{ id: 'm', text: 'Нечётное' }, { id: 'n', text: 'Нечётное' }]
    },
    { type: 'order', content: 'По убыванию', options }
]
const nav = { mode: 'free', allow_back: true, allow_skip: true }
const single = { option_id: 'a' }
const multiple = { option_ids: ['a', 'c'] }
const gap = { text: ' Четыре\nстрокой ниже ' }
const number = { value: 0.5 }
const match = {
    pairs: [
        { left_id: 'x', right_id: 'm' }, { left_id: 'y', right_id: 'n' }
    ]
}
const order = { ordered_ids: ['b', 'a', 'c'] }

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

function dialog(page, name) {
    return page.getByRole('dialog', { name, exact: true })
}

function recordForPlayer() {
    const record = savedTest()
    const base = record.sections[0].items[0]
    for (const [index, section] of record.sections.entries()) {
        section.selection_mode = 'all'
        section.selection_count = null
        const part = questions.slice(index * 3, index * 3 + 3)
        section.items = part.map((question, i) => ({
            ...base, id: crypto.randomUUID(), question_id: crypto.randomUUID(),
            question_type: question.type, sort_order: i + 1,
            question_title: question.content
        }))
    }
    record.questions_count = 6
    record.selected_questions_count = 6
    return record
}

async function serve(route, context) {
    const { record, replies, calls, errors } = context
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === '/api/auth/me') {
        return route.fulfill({ json: user })
    }
    if (pathname === root) {
        return route.fulfill({ json: { items: [record], total: 1 } })
    }
    if (pathname === root + '/' + record.id) {
        return route.fulfill({ json: record })
    }
    if (pathname === root + '/' + record.id + '/preview') {
        assert.equal(request.method(), 'POST')
        const body = request.postDataJSON()
        calls.push(body)
        if (body.action === 'close') {
            return route.fulfill({ status: 204 })
        }
        const next = await replies.shift()
        if (next === 'offline') {
            return route.abort()
        }
        if (next?.status) {
            return route.fulfill(next)
        }
        if (next) {
            return route.fulfill({ json: next })
        }
        errors.push('Лишний запрос ' + body.action)
        return route.fulfill({ status: 500 })
    }
    const empty = ['/api/admin/collaborators', '/api/admin/questions']
    if (!empty.includes(pathname)) {
        errors.push(pathname)
    }
    return route.fulfill({ json: { items: [], total: 0 } })
}

async function open(browser, record = recordForPlayer()) {
    const page = await browser.newPage()
    page.setDefaultTimeout(5000)
    const context = { record, page, errors: [], calls: [], replies: [] }
    page.on('pageerror', error => context.errors.push(error.message))
    await page.route('**/api/**', route => serve(route, context))
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    const row = page.getByRole('row', { name: record.name, exact: true })
    await row.dblclick()
    context.tab = button(page, 'Описание')
    await context.tab.click()
    context.trigger = button(page, 'Предпросмотр')
    await context.trigger.click()
    context.view = dialog(page, 'Предпросмотр «' + record.name + '»')
    await context.view.waitFor()
    return context
}

async function checkFocus(context) {
    const { view, trigger, tab } = context
    await view.waitFor({ state: 'hidden' })
    await trigger.page().locator('header button:focus').waitFor()
    assert.ok(await trigger.evaluate(node => node === document.activeElement))
    assert.equal(await tab.getAttribute('aria-current'), 'page')
}

async function close(context) {
    await checkFocus(context)
    assert.deepEqual(context.errors, [])
    assert.deepEqual(context.replies, [])
    await context.page.close()
}

function response(version, preview_id = 'first') {
    const server_time = '2026-12-29T10:00:00Z'
    return { preview_id, state_version: version, server_time }
}

function issued(record, index) {
    const section = record.sections[Math.floor(index / 3)]
    const item = section.items[index % 3]
    return { ...questions[index], item_id: item.id }
}

function step(context, version, index, answers = [], extra = {}) {
    const { record } = context
    const second = index >= 3
    const section = record.sections[second ? 1 : 0]
    const navigation = second ? { ...nav, mode: 'sequential' } : nav
    const offset = second ? 3 : 0
    return {
        ...response(version),
        state: {
            name: record.name, navigation, display: record.data.display,
            section_name: section.name, section_number: second ? 2 : 1,
            sections_count: 2, section_instructions: 'Инструкция раздела',
            position: index % 3 + 1, question_number: index + 1,
            questions_count: 6, answered_count: answers.filter(Boolean).length,
            section_answered: [0, 1, 2].map(n => Boolean(answers[n + offset])),
            question: issued(record, index), answer: answers[index] ?? null,
            ...extra
        }
    }
}

function attemptStep(context, version, index, answers, used = 0, locked = false) {
    const question = { ...issued(context.record, index), max_attempts: 2 }
    return step(context, version, index, answers, {
        question, attempts_used: used, attempts_remaining: 2 - used,
        answer_locked: locked
    })
}

async function submitAttempt(context, next, double = false) {
    const { view, replies, calls } = context
    const { question, answer, attempts_remaining, answer_locked } = next.state
    const before = calls.length
    replies.push(next)
    const submit = button(view, 'Ответить')
    if (double) {
        await submit.dblclick()
    } else {
        await submit.click()
    }
    await view.getByText('Осталось попыток — ' + attempts_remaining).waitFor()
    assert.deepEqual(calls.slice(before), [{
        action: 'attempt', preview_id: next.preview_id,
        state_version: next.state_version - 1, item_id: question.item_id, answer
    }])
    assert.equal(await submit.isDisabled(), answer_locked)
    const fields = view.locator('fieldset')
    const disabled = await fields.evaluate(node => node.disabled)
    assert.equal(disabled, answer_locked)
    if (answer_locked) {
        const controls = 'fieldset :is(input, select, textarea, button):enabled'
        assert.equal(await view.locator(controls).count(), 0, question.type)
    }
}

async function fit(view) {
    const fits = await view.evaluate(node => {
        return node.scrollWidth <= node.clientWidth &&
            node.clientWidth === innerWidth && node.clientHeight === innerHeight
    })
    assert.ok(fits, 'Предпросмотр должен помещаться по ширине экрана')
}

async function go(context, label, next) {
    const { view, replies, calls } = context
    replies.push(next)
    await button(view, label).click()
    if (next.state) {
        // При повторном запуске тот же текст ещё виден в разборе как h4.
        await view.getByRole('heading', {
            level: 2, name: next.state.question.content, exact: true
        }).waitFor()
    } else {
        await view.getByText('Результат предпросмотра').waitFor()
    }
    return calls.at(-1)
}

async function walkthrough(browser) {
    const context = await open(browser)
    const { view, trigger, record, page, calls } = context
    await fit(view)
    await view.getByText(record.data.description).waitFor()
    await view.getByText(record.data.instructions).waitFor()
    await view.getByText('Вопросов — 6').waitFor()
    await view.getByText('Время на тест — 01:30').waitFor()
    await view.getByText(/не сохраняется/).waitFor()
    await page.keyboard.press('Escape')
    await checkFocus(context)
    assert.deepEqual(calls, [])
    await trigger.click()
    const first = step(context, 1, 0)
    first.test_deadline = '2026-12-29T10:01:30Z'
    first.section_deadline = '2026-12-29T10:00:30Z'
    const start = await go(context, 'Начать', first)
    assert.equal(start.action, 'start')
    assert.equal(start.question_revisions.length, 6)
    await view.getByText('Основной').waitFor()
    await view.getByText('Инструкция раздела').waitFor()
    await view.getByRole('timer').getByText(/Раздел 00:/).waitFor()
    await view.getByText('Вопрос 1').waitFor()
    assert.ok(await button(view, 'Далее').isDisabled())
    assert.ok(!await button(view, 'Назад').isVisible())
    await view.getByRole('radio', { name: 'Четыре' }).check()
    const next = step(context, 2, 1, [single])
    const sent = await go(context, 'Далее', next)
    assert.deepEqual(sent, {
        preview_id: 'first', state_version: 1, action: 'move', position: 2,
        item_id: first.state.question.item_id, answer: single
    })
    await view.getByText('Отвечено 1 из 6').waitFor()
    const choices = view.getByRole('checkbox')
    await choices.first().check()
    await choices.last().check()
    assert.ok(await choices.nth(1).isDisabled())
    await choices.last().uncheck()
    assert.ok(await choices.nth(1).isEnabled())
    await choices.last().check()
    const answers = [single, multiple]
    const back = await go(context, 'Назад', step(context, 3, 0, answers))
    assert.deepEqual(back.answer, multiple)
    assert.equal(back.position, 1)
    assert.ok(await view.getByRole('radio').first().isChecked())
    const free = await go(context, 'Позиция 3, без ответа',
        step(context, 4, 2, answers))
    assert.equal(free.position, 3)
    const text = view.getByRole('textbox', { name: 'Текстовый ответ' })
    await text.fill(gap.text)
    answers.push(gap)
    await go(context, 'Назад', step(context, 5, 1, answers))
    assert.deepEqual(calls.at(-1).answer, gap)
    assert.ok(await choices.last().isChecked())
    await go(context, 'Далее', step(context, 6, 2, answers))
    assert.equal(await text.inputValue(), gap.text)
    const transition = step(context, 7, 3, answers)
    const section = await go(context, 'Завершить раздел', transition)
    assert.equal(section.next_section, true)
    assert.equal(section.position, undefined)
    assert.ok(!await button(view, 'Назад').isVisible())
    assert.equal(await view.getByRole('button', { name: /Позиция/ }).count(), 0)
    await page.setViewportSize({ width: 340, height: 640 })
    const numeric = view.getByRole('textbox', { name: 'Числовой ответ' })
    await numeric.fill('0.0000001')
    await button(view, 'Далее').click()
    await view.getByRole('alert').filter({ hasText: /6 знаков/ }).waitFor()
    assert.equal(calls.length, 7)
    await numeric.fill('0,5')
    answers.push(number)
    const submitted = await go(context, 'Далее', step(context, 8, 4, answers))
    assert.deepEqual(submitted.answer, number)
    const x = view.getByRole('combobox', { name: 'Три' })
    const y = view.getByRole('combobox', { name: 'Семь' })
    await x.selectOption('m')
    assert.ok(await y.locator('[value="m"]').isDisabled())
    assert.ok(await y.locator('[value="n"]').isEnabled())
    await button(view, 'Далее').click()
    await view.getByRole('alert').filter({ hasText: /Составьте/ }).waitFor()
    await y.selectOption('n')
    await fit(view)
    answers.push(match)
    const paired = await go(context, 'Далее', step(context, 9, 5, answers))
    assert.deepEqual(paired.answer, match)
    const raise = button(view, 'Переместить вверх «Пять»')
    await raise.press('Enter')
    const down = button(view, 'Переместить вниз «Пять»')
    await page.waitForFunction(() => document.activeElement?.textContent === '↓')
    assert.ok(await down.evaluate(node => node === document.activeElement))
    await fit(view)
    answers.push(order)
    const review = answers.map((answer, i) => ({
        ...issued(record, i), answer, correct_answers: [answer], is_correct: true
    }))
    Object.assign(review[5], {
        correct_answers: [{ ordered_ids: ['c', 'b', 'a'] }],
        is_correct: false, feedback: 'Начните с большего числа.'
    })
    const result = {
        completion_message: 'Готово!', is_passed: true, score_percent: 83.33,
        score: 5, max_score: 6, grade: 'Хорошо',
        sections: [
            { name: 'Основной', is_passed: true, review: review.slice(0, 3) },
            { name: 'Практика', score: 2, max_score: 3, review: review.slice(3) }
        ]
    }
    const final = { ...response(10), result }
    const finish = await go(context, 'Завершить тест', final)
    assert.equal(finish.action, 'finish')
    assert.equal(finish.state_version, 9)
    assert.deepEqual(finish.answer, order)
    for (const name of [
        'Тест пройден', '5 из 6', '83,33 %', 'Хорошо', 'Раздел пройден',
        '2 из 3', 'Готово!', 'Шесть → Пять → Четыре', 'Начните с большего числа.'
    ]) {
        await view.getByText(name, { exact: true }).waitFor()
    }
    assert.equal(await view.getByText('Правильный ответ').count(), 6)
    const textReview = view.getByRole('article').nth(2)
    assert.deepEqual(await textReview.locator('dd').allTextContents(),
        [gap.text, gap.text])
    await fit(view)
    const again = { ...step(context, 1, 1), preview_id: 'second' }
    await go(context, 'Пройти ещё раз', again)
    assert.deepEqual(calls.at(-2), {
        preview_id: 'first', state_version: 10, action: 'close'
    })
    assert.deepEqual(calls.at(-1), start)
    assert.equal(await view.getByRole('checkbox').count(), options.length)
    assert.equal(await view.getByText('Готово!').count(), 0)
    await page.keyboard.press('Escape')
    const prompt = dialog(page, 'Закрыть предпросмотр?')
    await prompt.waitFor()
    await page.keyboard.press('Escape')
    await prompt.waitFor({ state: 'hidden' })
    assert.ok(await view.isVisible())
    await page.keyboard.press('Escape')
    await button(prompt, 'Закрыть').click()
    await close(context)
    assert.deepEqual(calls.at(-1), {
        action: 'close', preview_id: 'second', state_version: 1
    })
}

async function attemptEditors(browser) {
    const context = await open(browser)
    const { view, page, calls } = context
    const submit = button(view, 'Ответить')
    const choices = view.getByRole('checkbox')
    const input = view.getByRole('textbox')
    const alert = view.getByRole('alert')
    const editors = [
        () => view.getByRole('radio').first().check(),
        async () => {
            await choices.first().check()
            await choices.last().check()
        },
        () => input.fill(gap.text),
        async () => {
            await input.fill('0.0000001')
            await submit.click()
            await alert.filter({ hasText: /6 знаков/ }).waitFor()
            await input.fill('0,5')
        },
        async () => {
            await view.getByRole('combobox', { name: 'Три' }).selectOption('m')
            await submit.click()
            await alert.filter({ hasText: /все пары/ }).waitFor()
            await view.getByRole('combobox', { name: 'Семь' }).selectOption('n')
        },
        () => button(view, 'Переместить вверх «Пять»').click()
    ]
    const expected = [single, multiple, gap, number, match, order]
    const answers = []
    let version = 1
    let current = attemptStep(context, version, 0, answers)
    await go(context, 'Начать', current)
    await page.setViewportSize({ width: 340, height: 640 })
    for (const [index, edit] of editors.entries()) {
        await view.getByText('Попытка ответа 1 из 2').waitFor()
        await view.getByText('Осталось попыток — 2').waitFor()
        assert.equal(await submit.isDisabled(), index !== 5)
        await edit()
        assert.equal(calls.length, version)
        await fit(view)
        answers.push(expected[index])
        const locked = attemptStep(context, ++version, index, answers, 1, true)
        await submitAttempt(context, locked)
        await view.getByText('Ответ изменить нельзя.').waitFor()
        await view.getByText('Отвечено ' + answers.length + ' из 6').waitFor()
        assert.ok(!await button(view, 'Пропустить').isVisible())
        assert.doesNotMatch(await view.innerText(), /Верно|Неверно|Правильный/)
        const item_id = current.state.question.item_id
        const finish = index === 5
        const label = finish ? 'Завершить тест' : 'Завершить раздел'
        const action = index % 3 === 2 ? label : 'Далее'
        const result = { completion_message: 'Готово' }
        version++
        current = finish
            ? { ...response(version), result }
            : attemptStep(context, version, index + 1, answers)
        const sent = await go(context, action, current)
        assert.equal(sent.action, finish ? 'finish' : 'move')
        assert.equal(sent.state_version, version - 1)
        assert.equal(sent.item_id, item_id)
        assert.equal(sent.answer, null)
    }
    await button(view, 'Закрыть').click()
    await close(context)
}

async function attemptLimits(browser) {
    const context = await open(browser)
    const { view, page, calls } = context
    const navigation = { ...nav, allow_skip: false, allow_back: false }
    const first = attemptStep(context, 1, 0, [])
    first.state.navigation = navigation
    await go(context, 'Начать', first)
    const radios = view.getByRole('radio')
    const next = button(view, 'Далее')
    const second = button(view, 'Позиция 2, без ответа')
    await radios.last().check()
    assert.ok(await next.isDisabled() && await second.isDisabled())
    assert.ok(!await button(view, 'Пропустить').isVisible())
    assert.ok(!await button(view, 'Завершить раздел').isVisible())
    const retry = attemptStep(context, 2, 0, [{ option_id: 'c' }], 1)
    retry.state.navigation = navigation
    await submitAttempt(context, retry, true)
    await view.getByText('Попытка ответа 2 из 2').waitFor()
    await view.getByText('Можно ответить ещё раз.').waitFor()
    assert.ok(await next.isEnabled() && await second.isEnabled())
    assert.ok(await button(view, 'Позиция 3, без ответа').isDisabled())
    await radios.nth(1).check()
    const answers = [{ option_id: 'b' }]
    const exhausted = attemptStep(context, 3, 0, answers, 2, true)
    exhausted.state.navigation = navigation
    await submitAttempt(context, exhausted)
    await view.getByText('Попытки исчерпаны.').waitFor()
    await view.getByText('Отвечено 1 из 6').waitFor()
    assert.ok(await radios.nth(1).isChecked())
    const moved = step(context, 4, 1, answers, { navigation })
    const sent = await go(context, 'Далее', moved)
    assert.equal(sent.answer, null)
    assert.ok(!await button(view, 'Ответить').isVisible())
    await view.getByRole('checkbox').first().check()
    assert.ok(!await button(view, 'Назад').isVisible())
    assert.ok(await button(view, 'Позиция 1, есть ответ').isDisabled())
    assert.equal(calls.length, 4)
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function attemptNavigation(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const first = attemptStep(context, 1, 0, [])
    await go(context, 'Начать', first)
    const radio = view.getByRole('radio').first()
    await radio.check()
    assert.ok(await button(view, 'Далее').isDisabled())
    const prompt = dialog(page, 'Перейти без отправки ответа?')
    await button(view, 'Пропустить').click()
    await prompt.getByText(/изменения ответа будут потеряны/).waitFor()
    await button(prompt, 'Отмена').click()
    assert.ok(await radio.isChecked())
    assert.equal(calls.length, 1)
    await button(view, 'Позиция 2, без ответа').click()
    replies.push(attemptStep(context, 2, 1, []))
    await button(prompt, 'Перейти').click()
    await view.getByText('Чётные числа').waitFor()
    assert.deepEqual(calls.at(-1), {
        preview_id: 'first', state_version: 1, action: 'move', position: 2,
        item_id: first.state.question.item_id, answer: null
    })
    const skip = await go(context, 'Пропустить', attemptStep(context, 3, 2, []))
    assert.equal(skip.answer, null)
    await view.getByText('Отвечено 0 из 6').waitFor()
    const input = view.getByRole('textbox')
    const answers = [null, null, gap]
    await input.fill(gap.text)
    await submitAttempt(context, attemptStep(context, 4, 2, answers, 1))
    await input.fill('Не отправлено')
    await button(view, 'Завершить раздел').click()
    const end = dialog(page, 'Завершить раздел?')
    await end.getByText(/потеряны.*без ответа — 2/).waitFor()
    await page.keyboard.press('Escape')
    await end.waitFor({ state: 'hidden' })
    assert.equal(await input.inputValue(), 'Не отправлено')
    await button(view, 'Позиция 1, без ответа').click()
    replies.push(attemptStep(context, 5, 0, answers))
    await button(prompt, 'Перейти').click()
    await view.getByText('Попытка ответа 1 из 2').waitFor()
    assert.ok(!await radio.isChecked())
    assert.equal(calls.at(-1).answer, null)
    const back = attemptStep(context, 6, 2, answers, 1)
    await go(context, 'Позиция 3, есть ответ', back)
    await view.getByText('Попытка ответа 2 из 2').waitFor()
    assert.equal(await input.inputValue(), gap.text)
    assert.ok(await input.isEditable())
    const sent = await go(context, 'Назад', attemptStep(context, 7, 1, answers))
    assert.equal(sent.answer, null)
    assert.equal(calls.length, 7)
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function attemptRecovery(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const first = attemptStep(context, 1, 3, [])
    await go(context, 'Начать', first)
    const input = view.getByRole('textbox')
    const submit = button(view, 'Ответить')
    const alert = view.getByRole('alert')
    await input.fill('0,5')
    replies.push({ status: 400, json: { message: 'Исправьте ответ' } })
    await submit.click()
    await alert.filter({ hasText: /Исправьте ответ/ }).waitFor()
    replies.push({ status: 413, body: '' })
    await submit.click()
    await alert.filter({ hasText: /Размер запроса/ }).waitFor()
    const conflict = {
        status: 409, json: { error: 'test_preview_state_conflict' }
    }
    replies.push(conflict, attemptStep(context, 2, 3, []))
    await submit.click()
    await alert.filter({ hasText: /не выполнен/ }).waitFor()
    assert.equal(await input.inputValue(), '0,5')
    await view.getByText('Попытка ответа 1 из 2').waitFor()
    const answers = [null, null, null, number]
    replies.push('offline', attemptStep(context, 3, 3, answers, 1))
    await submit.click()
    await view.getByText('Попытка ответа 2 из 2').waitFor()
    assert.ok(await input.isEditable())
    assert.equal(calls.at(-2).state_version, 2)
    assert.deepEqual(calls.at(-2).answer, number)
    await input.fill('0')
    replies.push('offline', 'offline')
    await submit.click()
    await alert.filter({ hasText: /соединение/ }).waitFor()
    assert.ok(await submit.isDisabled() && await input.isDisabled())
    answers[3] = { value: 0 }
    replies.push(attemptStep(context, 4, 3, answers, 2, true))
    await button(view, 'Обновить состояние').click()
    await view.getByText('Попытки исчерпаны.').waitFor()
    assert.ok(await submit.isDisabled() && await input.isDisabled())
    assert.equal(await input.inputValue(), '0')
    assert.ok(await button(view, 'Далее').isEnabled())
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'attempt', 'attempt', 'attempt', 'state',
        'attempt', 'state', 'attempt', 'state', 'state'
    ])
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function largeMatch(browser) {
    const context = await open(browser)
    const { view, page, record } = context
    const length = 128
    const left = Array.from({ length }, (_, i) => ({
        id: 'left-' + i, text: 'Строка ' + i
    }))
    const right = Array.from({ length }, (_, i) => ({
        id: 'right-' + i, text: 'Группа ' + Math.floor(i / 2)
    }))
    const question = { ...issued(record, 4), left, right }
    await go(context, 'Начать', step(context, 1, 4, [], { question }))
    const fields = view.locator('fieldset select')
    const options = fields.locator('option')
    assert.equal(await fields.count(), length)
    assert.ok(await options.count() <= 3 * length)

    const first = fields.first()
    const second = fields.nth(1)
    await first.click()
    await first.selectOption('right-0')
    await page.keyboard.press('Tab')
    assert.equal(await first.inputValue(), 'right-0')
    assert.equal(await second.locator('option').count(), length + 1)
    assert.ok(await second.locator('[value="right-0"]').isDisabled())
    assert.ok(await second.locator('[value="right-1"]').isEnabled())
    await second.selectOption('right-1')
    await first.focus()
    assert.equal(await second.inputValue(), 'right-1')
    assert.ok(await options.count() <= 3 * length)
    await first.selectOption('')
    await second.focus()
    await second.selectOption('right-0')
    assert.equal(await second.inputValue(), 'right-0')
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function skips(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const navigation = { ...nav, allow_back: false, allow_skip: false }
    await go(context, 'Начать', step(context, 1, 0, [], { navigation }))
    assert.ok(!await button(view, 'Пропустить').isVisible())
    assert.ok(!await button(view, 'Завершить раздел').isVisible())
    await view.getByRole('radio').first().check()
    assert.ok(await button(view, 'Позиция 3, без ответа').isDisabled())
    assert.ok(await button(view, 'Позиция 2, без ответа').isEnabled())
    await go(context, 'Далее', step(context, 2, 1, [single]))
    const skip = await go(context, 'Пропустить', step(context, 3, 2, [single]))
    assert.equal(skip.answer, null)
    await button(view, 'Завершить раздел').click()
    const prompt = dialog(page, 'Завершить раздел?')
    await prompt.getByText(/Вопросов без ответа — 2/).waitFor()
    await button(prompt, 'Отмена').click()
    assert.equal(calls.length, 3)
    const text = view.getByRole('textbox')
    await text.fill('Попытка')
    await button(view, 'Завершить раздел').click()
    await prompt.getByText(/Вопросов без ответа — 1/).waitFor()
    replies.push(step(context, 4, 3, [single, null, gap]))
    await button(prompt, 'Завершить раздел').click()
    await view.getByRole('textbox', { name: 'Числовой ответ' }).waitFor()
    await button(view, 'Завершить тест').click()
    const finish = dialog(page, 'Завершить тест?')
    await finish.getByText(/Вопросов без ответа — 4/).waitFor()
    await page.keyboard.press('Escape')
    await finish.waitFor({ state: 'hidden' })
    assert.equal(calls.length, 4)
    await button(view, 'Завершить тест').click()
    const result = { completion_message: 'Тест завершён.' }
    replies.push({ ...response(5), result })
    await button(finish, 'Завершить тест').click()
    await view.getByText('Тест завершён.').waitFor()
    assert.equal(calls.at(-1).answer, null)
    assert.equal(await view.locator('dl, article').count(), 0)
    assert.doesNotMatch(await view.innerText(), /пройден|Оценка|Баллы|Практика/)
    await page.keyboard.press('Escape')
    await close(context)
}

function withClock(data, deadline, now = 0) {
    const { state } = data
    const start = Date.parse(data.server_time)
    data.server_time = new Date(start + now * 1000).toISOString()
    data.question_deadline = new Date(start + deadline * 1000).toISOString()
    state.time_expired = now >= deadline
    state.answer_locked = state.time_expired || Boolean(state.answer_locked)
    state.section_expired = state.section_answered.map((_, i) =>
        i + 1 === state.position && state.time_expired
    )
    return data
}

async function pauseClock(page) {
    await page.clock.install()
    await page.clock.pauseAt(new Date(Date.now() + 10000))
}

async function delayedStart(browser, delay, limit) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    await pauseClock(page)
    for (const id of ['first', 'second']) {
        const show_timer = id === 'first'
        const label = id === 'first' ? 'Начать' : 'Пройти ещё раз'
        const start = Promise.withResolvers()
        const state = Promise.withResolvers()
        replies.push(start.promise, state.promise)
        const sent = page.waitForRequest(request =>
            request.url().endsWith('/preview') &&
            request.postDataJSON().action === 'start'
        )
        await button(view, label).click()
        await sent
        await page.clock.fastForward(delay)
        const initial = withClock(attemptStep(context, 1, 0, []), limit)
        initial.preview_id = id
        initial.state.display = { ...initial.state.display, show_timer }
        const elapsed = Math.max(delay / 1000, limit)
        const end = Date.parse(initial.server_time) + (elapsed + 1) * 1000
        initial.test_deadline = new Date(end).toISOString()
        const reading = page.waitForRequest('**/preview')
        start.resolve(initial)
        if (delay < limit * 1000) {
            const radio = view.getByRole('radio').first()
            await radio.check()
            await page.clock.fastForward(limit * 1000 - delay - 1)
            assert.ok(await button(view, 'Ответить').isEnabled())
            const timers = await view.getByRole('timer').count()
            assert.equal(timers, Number(show_timer))
            await page.clock.fastForward(1)
        }
        const request = await reading
        const body = request.postDataJSON()
        assert.deepEqual(body, { action: 'state', preview_id: id })
        assert.equal(await view.locator('fieldset input:enabled').count(), 0)
        const expired = withClock(attemptStep(context, 2, 0, []), limit, elapsed)
        expired.preview_id = id
        expired.state.display = initial.state.display
        expired.test_deadline = initial.test_deadline
        state.resolve(expired)
        await view.getByText('Время ответа истекло').waitFor()
        assert.ok(await view.getByRole('radio').first().isDisabled())
        const result = { completion_message: 'Тест завершён.' }
        replies.push({ ...response(3, id), result })
        await page.clock.fastForward(1000)
        await view.getByText('Тест завершён.').waitFor()
    }
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'state', 'state', 'close', 'start', 'state', 'state'
    ])
    await button(view, 'Закрыть').click()
    await close(context)
}

async function delayedSnapshot(browser, withTiming) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    await pauseClock(page)
    const start = Promise.withResolvers()
    const initial = withClock(attemptStep(context, 1, 2, []), 5)
    replies.push(start.promise)
    if (!withTiming) {
        replies.push(withClock(attemptStep(context, 1, 2, []), 5, 1))
    }
    const sent = page.waitForRequest('**/preview')
    await button(view, 'Начать').click()
    await sent
    await page.clock.fastForward(4000)
    const headers = withTiming ? { 'Server-Timing': 'preview;dur=4000' } : {}
    start.resolve({ status: 200, json: initial, headers })
    const input = view.getByRole('textbox')
    await input.fill('Сохранить ввод')
    const timer = view.getByRole('timer')
    if (withTiming) {
        await timer.getByText('Вопрос 00:05').waitFor()
    }

    // Из первых пяти секунд четыре заняла подготовка снимка на сервере.
    await page.clock.fastForward(1000)
    await timer.getByText('Вопрос 00:04').waitFor()
    assert.ok(await input.isEditable())
    assert.equal(await input.inputValue(), 'Сохранить ввод')
    assert.ok(await button(view, 'Ответить').isEnabled())
    assert.equal(await view.getByRole('alert').count(), 0)
    await page.clock.fastForward(3999)
    assert.equal(calls.length, withTiming ? 1 : 2)
    replies.push(withClock(attemptStep(context, 2, 2, []), 5, 5))
    await page.clock.fastForward(1)
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(await input.isDisabled())
    const actions = withTiming ? ['start', 'state'] : ['start', 'state', 'state']
    assert.deepEqual(calls.map(call => call.action), actions)
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function overlappingClocks(browser) {
    const context = await open(browser)
    const { view, page, calls, replies, record } = context
    const display = { ...record.data.display, show_timer: false }
    const first = withClock(step(context, 1, 0, [], { display }), 5)
    function current(version, now, answers = []) {
        const used = answers.length ? 1 : 0
        const data = attemptStep(context, version, 2, answers, used)
        const response = withClock(data, 8, now)
        response.state.display = display
        response.state.section_expired[0] = now >= 5
        return response
    }

    await pauseClock(page)
    await go(context, 'Начать', first)
    await page.clock.fastForward(3000)
    await go(context, 'Позиция 3, без ответа', current(2, 3))
    assert.equal(await view.getByRole('timer').count(), 0)
    const input = view.getByRole('textbox')
    await input.fill('а')
    const pending = Promise.withResolvers()
    replies.push(pending.promise)
    await page.clock.fastForward(1999)
    assert.equal(calls.length, 2)
    await page.clock.fastForward(1)
    await view.locator('[aria-busy="true"]').waitFor()
    assert.ok(await button(view, 'Ответить').isDisabled())
    assert.ok(await button(view, 'Назад').isDisabled())
    await page.clock.fastForward(250)
    await page.keyboard.type('б')
    pending.resolve(current(3, 5))
    await button(view, 'Позиция 1, без ответа, время истекло').waitFor()
    assert.deepEqual(calls.slice(2), [{ action: 'state', preview_id: 'first' }])
    await page.keyboard.type('в')
    assert.equal(await input.inputValue(), 'абв')
    assert.ok(await input.evaluate(node => node === document.activeElement))
    assert.equal(await view.getByRole('alert').count(), 0)
    await page.clock.fastForward(2650)
    const answers = [null, null, { text: 'абв' }]
    await submitAttempt(context, current(4, 7.9, answers))
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function expireDuringRefresh(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    await pauseClock(page)
    await go(context, 'Начать', withClock(step(context, 1, 0), 2))
    await go(context, 'Позиция 3, без ответа', withClock(step(context, 2, 2), 3))
    const input = view.getByRole('textbox')
    await input.fill('Не отправлено')
    const pending = Promise.withResolvers()
    const partial = withClock(step(context, 3, 2), 3, 2)
    const expired = withClock(step(context, 4, 2), 3, 3)
    partial.state.section_expired[0] = true
    expired.state.section_expired[0] = true
    replies.push(pending.promise, expired)
    await page.clock.fastForward(2000)
    await view.locator('[aria-busy="true"]').waitFor()
    assert.ok(await input.isEditable())
    await page.clock.fastForward(1000)
    await view.getByRole('timer').getByText('Вопрос 00:00').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(calls.length, 3)
    pending.resolve(partial)
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(await input.inputValue(), '')
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'move', 'state', 'state'
    ])
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function hintsAndTimers(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const hint = '  Сложите числа.\nПроверьте сумму.  '
    const deadlines = {
        test_deadline: '2026-12-29T10:00:30Z',
        section_deadline: '2026-12-29T10:00:20Z'
    }
    function first(version, now) {
        const used = version === 1 ? 0 : 1
        const data = attemptStep(context, version, 0, used ? [single] : [], used)
        data.state.question.hint = hint
        return withClock({ ...data, ...deadlines }, 6, now)
    }

    await pauseClock(page)
    await page.setViewportSize({ width: 340, height: 640 })
    await go(context, 'Начать', first(1, 0))
    const timer = view.getByRole('timer')
    const times = timer.locator('span')
    assert.deepEqual(await times.allTextContents(), [
        'Тест 00:30', 'Раздел 00:20', 'Вопрос 00:06'
    ])
    const toggle = button(view, 'Подсказка')
    const help = view.getByText('Сложите числа.', { exact: false })
    assert.equal(await toggle.getAttribute('aria-expanded'), 'false')
    assert.ok(!await help.isVisible())
    await toggle.press('Enter')
    const controls = await toggle.getAttribute('aria-controls')
    assert.equal(controls, await help.getAttribute('id'))
    assert.equal(await help.innerText(), hint)
    await toggle.click()
    assert.ok(!await help.isVisible())
    await toggle.click()
    await fit(view)
    assert.equal(calls.length, 1)
    await view.getByText('Попытка ответа 1 из 2').waitFor()
    await page.clock.fastForward(1000)
    const radios = view.getByRole('radio')
    await radios.first().check()
    await submitAttempt(context, first(2, 1))
    assert.ok(await help.isVisible())
    await timer.getByText('Вопрос 00:05').waitFor()

    const second = step(context, 3, 1, [single])
    second.server_time = '2026-12-29T10:00:01Z'
    await go(context, 'Далее', { ...second, ...deadlines })
    assert.equal(await toggle.count(), 0)
    assert.equal(await help.count(), 0)
    assert.equal(await timer.getByText(/Вопрос/).count(), 0)
    await page.clock.fastForward(2000)
    await go(context, 'Назад', first(4, 3))
    await timer.getByText('Вопрос 00:03').waitFor()
    assert.equal(await toggle.getAttribute('aria-expanded'), 'false')
    assert.ok(await radios.first().isChecked())
    await radios.last().check()
    await button(view, 'Далее').click()
    const prompt = dialog(page, 'Перейти без отправки ответа?')
    await prompt.waitFor()
    replies.push(first(5, 6))
    await page.clock.fastForward(3000)
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(!await prompt.isVisible())
    assert.ok(await radios.first().isDisabled())
    assert.ok(await radios.first().isChecked())
    assert.ok(await button(view, 'Далее').isEnabled())
    assert.equal(await view.getByRole('alert').count(), 0)
    await page.clock.fastForward(1000)
    await timer.getByText('Раздел 00:13').waitFor()
    assert.deepEqual(await times.allTextContents(), [
        'Тест 00:23', 'Раздел 00:13', 'Вопрос 00:00'
    ])
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'attempt', 'move', 'move', 'state'
    ])
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function hiddenQuestionClock(browser) {
    const context = await open(browser)
    const { view, page, calls, replies, record } = context
    const navigation = { ...nav, allow_skip: false }
    const display = { ...record.data.display, show_timer: false }
    const answers = [single, multiple]
    const settings = { navigation, display }
    const first = withClock(step(context, 1, 2, answers, settings), 2)
    const expired = withClock(step(context, 2, 2, answers, settings), 2, 3)
    await pauseClock(page)
    await go(context, 'Начать', first)
    assert.equal(await view.getByRole('timer').count(), 0)
    const input = view.getByRole('textbox')
    await input.fill('Не отправлено')
    replies.push(expired)
    // В фоновой вкладке колбэк таймера не выполнился. Возврат должен
    // немедленно сверить состояние, даже если часы системы изменились.
    await page.clock.setSystemTime(new Date('2040-01-01'))
    await page.evaluate(() => {
        const now = performance.now.bind(performance)
        performance.now = () => now() + 3000
        document.dispatchEvent(new Event('visibilitychange'))
    })
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(await input.inputValue(), '')
    assert.equal(await view.getByRole('timer').count(), 0)
    await button(view, 'Позиция 3, без ответа, время истекло').waitFor()
    await page.clock.fastForward(3000)
    assert.deepEqual(calls.slice(1), [{ action: 'state', preview_id: 'first' }])
    await button(view, 'Завершить раздел').click()
    const prompt = dialog(page, 'Завершить раздел?')
    replies.push(step(context, 3, 3, answers))
    await button(prompt, 'Завершить раздел').click()
    await view.getByText('Половина единицы').waitFor()
    assert.equal(calls.at(-1).answer, null)
    assert.equal(calls.at(-1).state_version, 2)
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function delayedAttempt(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const first = withClock(attemptStep(context, 1, 2, []), 2)
    await pauseClock(page)
    await go(context, 'Начать', first)
    const input = view.getByRole('textbox')
    await input.fill(gap.text)
    const pending = Promise.withResolvers()
    const answers = [null, null, gap]
    const accepted = withClock(attemptStep(context, 2, 2, answers, 1), 2, 1)
    const expired = withClock(attemptStep(context, 3, 2, answers, 1), 2, 3)
    replies.push(pending.promise, expired)
    const sent = page.waitForRequest('**/preview')
    await button(view, 'Ответить').click()
    await sent
    await page.clock.fastForward(3000)
    await view.getByRole('timer').getByText('Вопрос 00:00').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(calls.length, 2)
    pending.resolve(accepted)
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(await input.inputValue(), gap.text)
    const actions = calls.map(call => call.action)
    assert.deepEqual(actions, ['start', 'attempt', 'state'])
    assert.equal(await view.getByRole('alert').count(), 0)
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function delayedRecovery(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    function state(version, now) {
        const data = attemptStep(context, version, 2, [])
        return withClock(data, 3, now)
    }
    await pauseClock(page)
    await go(context, 'Начать', state(1, 0))
    const input = view.getByRole('textbox')
    await input.fill(gap.text)
    const pending = Promise.withResolvers()
    replies.push('offline', pending.promise, state(2, 4))
    const reading = page.waitForRequest(request => {
        const url = request.url()
        return url.endsWith('/preview') && request.postDataJSON().action === 'state'
    })
    await button(view, 'Ответить').click()
    await reading
    await page.clock.fastForward(4000)
    assert.ok(await input.isDisabled())
    // Сервер не принял попытку и отправил прежнюю версию ещё до истечения срока.
    pending.resolve(state(1, 1))
    await view.getByText('Время ответа истекло').waitFor()
    assert.ok(await input.isDisabled())
    assert.equal(await input.inputValue(), '')
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'attempt', 'state', 'state'
    ])
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function delayedState(browser) {
    const context = await open(browser)
    const { view, page, calls, replies } = context
    const first = withClock(step(context, 1, 0), 1)
    const expired = withClock(step(context, 2, 0), 1, 1)
    first.section_deadline = '2026-12-29T10:00:02Z'
    expired.section_deadline = first.section_deadline
    const second = withClock(step(context, 3, 3), 5, 3)
    await pauseClock(page)
    await go(context, 'Начать', first)
    const pending = Promise.withResolvers()
    replies.push(pending.promise, second)
    const sent = page.waitForRequest('**/preview')
    await page.clock.fastForward(1000)
    await sent
    await page.clock.fastForward(2000)
    assert.ok(await view.getByRole('radio').first().isDisabled())
    assert.equal(calls.length, 2)
    pending.resolve(expired)
    await view.getByText('Половина единицы').waitFor()
    await view.getByRole('timer').getByText('Вопрос 00:02').waitFor()
    assert.ok(await view.getByRole('textbox').isEditable())

    // Ошибка чтения на границе не должна зациклить автоматические запросы.
    replies.push({ status: 400, json: { message: 'Не удалось прочитать' } })
    await page.clock.fastForward(2000)
    await view.getByRole('alert').filter({ hasText: /прочитать/ }).waitFor()
    assert.ok(await view.getByRole('textbox').isDisabled())
    await page.clock.fastForward(2000)
    replies.push(withClock(step(context, 4, 3), 5, 7))
    await button(view, 'Обновить состояние').click()
    await view.getByText('Время ответа истекло').waitFor()
    assert.deepEqual(calls.map(call => call.action), [
        'start', 'state', 'state', 'state', 'state'
    ])
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

async function timed(browser) {
    const context = await open(browser)
    const { view, page, calls, replies, record } = context
    const display = {
        show_section_name: false, show_timer: false,
        show_progress: false, show_question_number: false
    }
    const first = withClock(step(context, 1, 0, [], { display }), 2)
    first.section_deadline = first.question_deadline
    const second = withClock(step(context, 2, 3), 4, 2)
    second.test_deadline = second.question_deadline
    second.section_deadline = second.question_deadline
    const review = [{ ...issued(record, 0), feedback: 'Пропущено' }]
    const result = {
        completion_message: 'Время вышло', is_passed: false,
        sections: [{ review }]
    }
    await pauseClock(page)
    await go(context, 'Начать', first)
    assert.equal(await view.locator('progress, [role=timer]').count(), 0)
    assert.doesNotMatch(await view.innerText(), /Вопрос 1|Отвечено|Основной/)
    await view.getByText('Инструкция раздела').waitFor()
    await page.clock.setSystemTime(new Date('2040-01-01'))
    await page.clock.fastForward(1500)
    assert.equal(calls.length, 1)
    await view.getByRole('radio').first().check()
    replies.push(second)
    await page.clock.fastForward(750)
    await view.getByText('Половина единицы').waitFor()
    await view.getByRole('timer').waitFor()
    await view.getByRole('textbox').fill('0.5')
    await button(view, 'Завершить тест').click()
    const prompt = dialog(page, 'Завершить тест?')
    await prompt.waitFor()
    replies.push({ ...response(3), result })
    await page.clock.fastForward(2250)
    await view.getByText('Время вышло').waitFor()
    assert.ok(!await prompt.isVisible())
    const state = { preview_id: 'first', action: 'state' }
    assert.deepEqual(calls.slice(1), [state, state])
    await view.getByText('Тест не пройден').waitFor()
    await view.getByText('Пропущено').waitFor()
    const content = await view.innerText()
    assert.doesNotMatch(content, /Ваш ответ|Правильный ответ|Баллы|Оценка/)
    await page.clock.resume()
    await button(view, 'Закрыть').click()
    await close(context)
}

function playerResult(record, show, solutions, feedback) {
    const result = { completion_message: 'Тест завершён.' }
    if (!show) {
        return result
    }
    const first = { name: 'Основной' }
    const second = { name: 'Практика' }
    result.score = 4
    result.max_score = 6
    result.sections = [first, second]
    if (!solutions && !feedback) {
        return result
    }

    const choice = issued(record, 0)
    const text = issued(record, 2)
    const numeric = issued(record, 3)
    if (solutions) {
        Object.assign(choice, {
            answer: single, is_correct: true, correct_answers: [single]
        })
        Object.assign(text, {
            answer: gap, is_correct: true,
            correct_conditions: [{ operator: 'contains', text: 'Четыре' }]
        })
        Object.assign(numeric, {
            answer: number, is_correct: false,
            correct_conditions: [
                { operator: 'range', value: -0.5, upper_bound: 0 },
                { operator: 'tolerance', value: 1, tolerance: 0.000001 },
                { operator: 'gt', value: 10 }
            ]
        })
    }
    if (feedback) {
        text.feedback = 'Есть совпадение.\nОтлично!'
        numeric.feedback = 'Проверьте границы.'
    }
    if (solutions && feedback) {
        choice.explanation = 'Сумма двух двоек.'
        numeric.explanation = 'Границы включены.\nДостаточно одного условия.'
    }
    first.review = [choice, text]
    second.review = [numeric]
    return result
}

async function reviewModes(browser) {
    const context = await open(browser)
    const { record, view, page } = context
    await page.setViewportSize({ width: 340, height: 640 })
    const answers = [single, multiple, gap, number, match, order]
    let begin = 'Начать'
    // У скрытого результата для всех комбинаций флагов одинаковая выдача.
    for (const [show, solutions, feedback] of [
        [true, true, true], [true, true, false], [true, false, true],
        [true, false, false], [false, false, false]
    ]) {
        const initial = step(context, 1, 5, answers)
        initial.preview_id = crypto.randomUUID()
        await go(context, begin, initial)
        const result = playerResult(record, show, solutions, feedback)
        const final = response(2, initial.preview_id)
        await go(context, 'Завершить тест', { ...final, result })
        begin = 'Пройти ещё раз'
        await view.getByText('Тест завершён.').waitFor()
        const rows = view.getByRole('article')
        const content = await view.innerText()
        assert.equal(content.includes('4 из 6'), show)
        assert.equal(content.includes('Практика'), show)
        assert.equal(await rows.count(), solutions || feedback ? 3 : 0)
        for (const label of [
            'Ваш ответ', 'Правильный ответ', 'Условие правильного ответа',
            'Достаточно выполнить одно из условий', 'Содержит «Четыре»',
            'Верно', 'Неверно', 'Больше 10'
        ]) {
            assert.equal(content.includes(label), solutions, label)
        }
        assert.equal(content.includes('Есть совпадение.\nОтлично!'), feedback)
        assert.equal(content.includes('Проверьте границы.'), feedback)
        const explain = solutions && feedback
        assert.equal(content.includes('Сумма двух двоек.'), explain)
        assert.equal(content.includes('Объяснение правильного ответа'), explain)
        const explanation = 'Границы включены.\nДостаточно одного условия.'
        assert.equal(content.includes(explanation), explain)
        if (solutions) {
            assert.deepEqual(await rows.nth(1).locator('dd').allTextContents(),
                [gap.text, 'Содержит «Четыре»'])
            assert.deepEqual(await rows.nth(2).locator('dd').allTextContents(), [
                '0,5', 'От -0,5 до 0 включительно', '1 ± 0,000001', 'Больше 10'
            ])
        } else {
            assert.equal(await rows.locator('dl').count(), 0)
        }
        await fit(view)
    }
    await button(view, 'Закрыть').click()
    await close(context)
}

async function recovery(browser) {
    const context = await open(browser)
    const { view, calls, replies } = context
    await go(context, 'Начать', step(context, 1, 2))
    const input = view.getByRole('textbox')
    await input.fill('Слишком длинный ответ')
    replies.push({ status: 413, body: '' })
    await button(view, 'Назад').click()
    await view.getByRole('alert').filter({ hasText: /Размер запроса/ }).waitFor()
    assert.equal(await input.inputValue(), 'Слишком длинный ответ')
    assert.ok(await input.isEditable())
    assert.ok(!await button(view, 'Обновить состояние').isVisible())
    await input.fill('Не потерять')
    replies.push('offline', 'offline')
    await button(view, 'Назад').click()
    await view.getByRole('alert').filter({ hasText: /соединение/ }).waitFor()
    assert.ok(await button(view, 'Назад').isDisabled())
    replies.push(step(context, 1, 2))
    await button(view, 'Обновить состояние').click()
    await view.getByRole('alert').filter({ hasText: /не выполнен/ }).waitFor()
    assert.equal(await input.inputValue(), 'Не потерять')
    replies.push('offline', step(context, 2, 1))
    await button(view, 'Назад').click()
    await view.getByText('Чётные числа').waitFor()
    assert.deepEqual(calls.map(call => call.action),
        ['start', 'move', 'move', 'state', 'state', 'move', 'state'])
    replies.push({ status: 410, json: { error: 'test_preview_expired' } })
    await button(view, 'Пропустить').click()
    await view.getByRole('alert').filter({ hasText: /истёк/ }).waitFor()
    await button(view, 'Начать').waitFor()
    await button(view, 'Закрыть').click()
    await close(context)
}

function repeatedTest({ hidden = false, diagnostic = false } = {}) {
    const record = recordForPlayer()
    const { data } = record
    data.schema_version = 2
    data.passing_mode = diagnostic ? 'none' : 'percent'
    data.require_all_sections = false
    data.attempts = {
        limit: diagnostic ? 2 : 3, interval_seconds: 60,
        allow_after_pass: !diagnostic, reselect_questions: false,
        result_policy: diagnostic ? 'last' : 'best'
    }
    data.display.show_progress = false
    data.display.show_timer = false
    data.results.show_result = !hidden
    data.results.show_correct_answers = true
    data.navigation = { ...nav, show_question_map: false }
    if (diagnostic) {
        record.passing_percent = null
        record.sections[0].passing_percent = null
    }
    const [section] = record.sections
    section.items = [section.items[0]]
    section.items[0].max_answer_attempts = 2
    record.sections = [section]
    record.sections_count = 1
    record.questions_count = 1
    record.selected_questions_count = 1
    return record
}

function assignment(record, attempt_number, is_final = false) {
    const attempt_limit = record.data.attempts.limit
    const attempts_remaining = is_final ? 0 : attempt_limit - attempt_number
    return {
        attempt_number, attempt_limit, attempts_remaining,
        is_final, can_start_next: false
    }
}

const availableAt = '2026-12-29T10:01:00Z'

function round(context, version, attempt, answer) {
    const answers = answer ? [answer] : []
    const used = answer ? 1 : 0
    const locked = answer?.option_id === single.option_id
    const data = attemptStep(context, version, 0, answers, used, locked)
    data.assignment = assignment(context.record, attempt)
    if (attempt === 2) {
        data.server_time = availableAt
    }
    Object.assign(data.state, {
        sections_count: 1, questions_count: 1, section_answered: [!!answer],
        navigation: context.record.data.navigation
    })
    data.state.question.hint = 'Вспомните таблицу сложения.'
    return data
}

function outcome(record, version, number, phase) {
    const { data } = record
    const final = phase === 'final'
    const output = response(version)
    output.assignment = assignment(record, number, final)
    if (phase === 'ready' || number === 2) {
        output.server_time = availableAt
    }
    if (phase === 'waiting') {
        output.assignment.next_attempt_at = number === 1
            ? availableAt
            : '2026-12-29T10:02:00Z'
    }
    output.assignment.can_start_next = phase === 'ready'
    if (phase === 'ready') {
        output.assignment.start_before = '2027-01-05T10:00:00Z'
    }
    output.result = { completion_message: data.completion_message }
    if (!data.results.show_result) {
        return output
    }

    const first = { score: 2, max_score: 2, score_percent: 100, grade: 'Отлично' }
    const second = { score: 0, max_score: 2, score_percent: 0, grade: 'Плохо' }
    if (data.passing_mode !== 'none') {
        first.is_passed = true
        second.is_passed = false
    }
    Object.assign(output.result, number === 1 ? first : second)
    const best = data.attempts.result_policy === 'best' || number === 1
    output.credited_result = best
        ? { ...first, attempt_number: 1 }
        : { ...second, attempt_number: 2 }
    if (final) {
        const row = {
            ...issued(record, 0), answer: best ? single : { option_id: 'b' },
            correct_answers: [single], is_correct: best,
            explanation: 'Сумма двух двоек.', feedback: 'Повторите сложение.'
        }
        const section = {
            name: 'Основной', score: best ? 2 : 0, max_score: 2,
            score_percent: best ? 100 : 0, review: [row]
        }
        if (record.sections[0].passing_percent != null) {
            section.is_passed = best
        }
        output.credited_result.sections = [section]
    }
    return output
}

async function focusOn(locator) {
    await locator.waitFor()
    assert.ok(await locator.evaluate(node => node === document.activeElement))
}

async function firstResult(context) {
    const { record, view, replies, calls } = context
    const limit = record.data.attempts.limit
    await view.getByText('Попыток прохождения — ' + limit).waitFor()
    await view.getByText(/Интервал между попытками — 01:00/).waitFor()
    assert.deepEqual(calls, [])
    await go(context, 'Начать', round(context, 1, 1))
    await focusOn(view.getByRole('heading', { name: 'Два плюс два' }))
    await view.getByText('Попытка прохождения 1 из ' + limit).waitFor()
    await view.getByText('Попытка ответа 1 из 2').waitFor()
    await button(view, 'Подсказка').press('Enter')
    await view.getByText('Вспомните таблицу сложения.').waitFor()
    await view.getByRole('radio').first().check()
    await submitAttempt(context, round(context, 2, 1, single))
    replies.push(outcome(record, 3, 1, 'waiting'))
    await button(view, 'Завершить попытку').press('Enter')
    await focusOn(view.getByRole('heading', { name: 'Промежуточный результат' }))
    await view.getByText(record.data.completion_message).waitFor()
    await view.getByText('Осталось прохождений — ' + (limit - 1)).waitFor()
    const timer = view.getByRole('timer')
    await timer.getByText(/До следующей попытки — 0/).waitFor()
    assert.equal(calls.at(-1).action, 'finish')
    assert.equal(await view.getByRole('article').count(), 0)
    assert.doesNotMatch(await view.innerText(), /объяснение|сумма двух двоек/i)
    assert.ok(!await button(view, 'Следующая попытка').isVisible())
    await fit(view)
}

const skipWait = 'Перейти к следующей доступной попытке'

async function cancelAction(context, label) {
    const { page, view, calls } = context
    const before = calls.length
    const trigger = button(view, label)
    await trigger.press('Enter')
    const prompt = dialog(page, label + '?')
    await prompt.waitFor()
    await page.keyboard.press('Escape')
    await prompt.waitFor({ state: 'hidden' })
    await focusOn(trigger)
    assert.equal(calls.length, before)
}

async function repeatedAttempts(browser) {
    const record = repeatedTest()
    const context = await open(browser, record)
    const { page, view, calls, replies } = context
    await page.setViewportSize({ width: 320, height: 640 })
    await view.getByText(/Засчитывается лучшая попытка/).waitFor()
    await fit(view)
    await firstResult(context)
    await view.getByText('Засчитывается последняя попытка — 1').waitFor()
    await cancelAction(context, 'Завершить назначение')
    await cancelAction(context, 'Запустить заново')
    replies.push(outcome(record, 4, 1, 'ready'))
    await button(view, skipWait).press('Enter')
    await focusOn(button(view, 'Следующая попытка'))
    assert.deepEqual(calls.at(-1), {
        action: 'advance_wait', preview_id: 'first', state_version: 3
    })
    assert.equal(await view.getByRole('timer').count(), 0)
    const request = await go(context, 'Следующая попытка', round(context, 5, 2))
    assert.deepEqual(request, {
        action: 'next_attempt', preview_id: 'first', state_version: 4
    })
    await focusOn(view.getByRole('heading', { name: 'Два плюс два' }))
    await view.getByText('Попытка прохождения 2 из 3').waitFor()
    await view.getByText('Попытка ответа 1 из 2').waitFor()
    assert.equal(await view.locator('input:checked').count(), 0)
    assert.equal(await button(view, 'Подсказка').getAttribute('aria-expanded'),
        'false')
    await fit(view)
    await view.getByRole('radio').nth(1).check()
    await submitAttempt(context, round(context, 6, 2, { option_id: 'b' }))
    await view.getByText('Попытка ответа 2 из 2').waitFor()
    replies.push(outcome(record, 7, 2, 'waiting'))
    await button(view, 'Завершить попытку').click()
    const credit = view.getByRole('region', { name: 'Засчитываемая попытка — 1' })
    const latest = view.getByRole('region', { name: 'Последняя попытка — 2' })
    await credit.getByText('Тест пройден').waitFor()
    await latest.getByText('Тест не пройден').waitFor()
    await view.getByText('Осталось прохождений — 1').waitFor()
    assert.equal(await view.getByRole('article').count(), 0)
    await button(view, 'Завершить назначение').click()
    const confirm = dialog(page, 'Завершить назначение?')
    await confirm.getByText(/Оставшиеся попытки станут недоступны/).waitFor()
    replies.push(outcome(record, 8, 2, 'final'))
    await button(confirm, 'Завершить назначение').press('Enter')
    await focusOn(view.getByRole('heading', { name: 'Итог назначения' }))
    assert.deepEqual(calls.at(-1), {
        action: 'finalize', preview_id: 'first', state_version: 7
    })
    await credit.getByText('2 из 2').waitFor()
    await latest.getByText('0 из 2').waitFor()
    await view.getByText('Результаты разделов за попытку 1').waitFor()
    const review = view.getByRole('article')
    await review.getByText('Сумма двух двоек.').waitFor()
    await review.getByText('Повторите сложение.').waitFor()
    assert.deepEqual(await review.locator('dd').allTextContents(),
        ['Четыре', 'Четыре'])
    for (const name of [skipWait, 'Следующая попытка', 'Завершить назначение']) {
        assert.ok(!await button(view, name).isVisible())
    }
    await fit(view)
    const restart = { ...round(context, 1, 1), preview_id: 'second' }
    await go(context, 'Запустить заново', restart)
    assert.deepEqual(calls.at(-2), {
        action: 'close', state_version: 8, preview_id: 'first'
    })
    assert.deepEqual(calls.at(-1), calls[0])
    await view.getByText('Попытка прохождения 1 из 3').waitFor()
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
    assert.equal(calls.at(-1).preview_id, 'second')
}

async function diagnosticAttempts(browser) {
    const record = repeatedTest({ diagnostic: true })
    const context = await open(browser, record)
    const { view, page, calls, replies } = context
    await view.getByText(/Засчитывается последняя попытка.*ухудшить/).waitFor()
    await view.getByText(/Диагностический тест/).waitFor()
    await pauseClock(page)
    await firstResult(context)
    await page.clock.fastForward(59000)
    await view.getByText('До следующей попытки — 00:01').waitFor()
    await button(view, 'Завершить назначение').press('Enter')
    const prompt = dialog(page, 'Завершить назначение?')
    await prompt.waitFor()
    // Окончание интервала не должно закрыть диалог за пользователя.
    const ready = outcome(record, 3, 1, 'ready')
    replies.push(ready)
    await page.clock.fastForward(1000)
    assert.ok(await prompt.isVisible())
    await page.keyboard.press('Escape')
    await button(view, 'Следующая попытка').waitFor()
    assert.deepEqual(calls.at(-1), { action: 'state', preview_id: 'first' })
    const next = await go(context, 'Следующая попытка', round(context, 4, 2))
    assert.equal(next.state_version, 3)
    await view.getByRole('radio').nth(1).check()
    await submitAttempt(context, round(context, 5, 2, { option_id: 'b' }))
    replies.push(outcome(record, 6, 2, 'final'))
    await button(view, 'Завершить попытку').press('Enter')
    await view.getByText('Итог назначения').waitFor()
    await view.getByText('Диагностический тест завершён.').waitFor()
    await view.getByText('Засчитывается последняя попытка — 2').waitFor()
    await view.getByRole('region').getByText('0 из 2').waitFor()
    await view.getByText('Плохо').waitFor()
    assert.doesNotMatch(await view.innerText(), /пройден|Отлично|2 из 2/i)
    const review = view.getByRole('article')
    const answers = await review.locator('dd').allTextContents()
    assert.deepEqual(answers, ['Пять', 'Четыре'])
    assert.ok(!await button(view, 'Завершить назначение').isVisible())
    await page.clock.resume()
    await page.keyboard.press('Escape')
    await close(context)
}

async function readyTimeout(browser) {
    const record = repeatedTest()
    record.completion_period_days = 1
    record.time_limit_seconds = 86400 - 70
    record.data.deadline_policy = 'require_full_time'
    const context = await open(browser, record)
    const { view, page, calls, replies } = context
    await pauseClock(page)
    await firstResult(context)
    const ready = outcome(record, 4, 1, 'ready')
    ready.assignment.start_before = '2026-12-29T10:01:10.000000001Z'
    replies.push(ready)
    await button(view, skipWait).press('Enter')
    await button(view, 'Следующая попытка').waitFor()
    const final = outcome(record, 5, 1, 'final')
    final.server_time = '2026-12-29T10:01:10.001Z'
    replies.push(final)
    await page.clock.fastForward(9999)
    assert.equal(calls.at(-1).action, 'advance_wait')
    await page.clock.fastForward(2)
    await view.getByText('Итог назначения').waitFor()
    assert.deepEqual(calls.at(-1), { action: 'state', preview_id: 'first' })
    assert.ok(await button(view, 'Следующая попытка').isHidden())
    await view.getByRole('article').getByText('Сумма двух двоек.').waitFor()
    await page.clock.resume()
    await button(view, 'Закрыть').click()
    await close(context)
}

async function hiddenAttempts(browser) {
    const record = repeatedTest({ hidden: true })
    const context = await open(browser, record)
    const { view, page, calls, replies } = context
    async function checkHidden() {
        const text = await view.innerText()
        assert.ok(text.includes(record.data.completion_message))
        assert.doesNotMatch(text, /пройден|засчитыва|диагностич|баллы|оценка|%/i)
        assert.equal(await view.locator('article, dl, h3').count(), 0)
    }
    await firstResult(context)
    await checkHidden()
    await button(view, 'Запустить заново').press('Enter')
    const prompt = dialog(page, 'Запустить заново?')
    await prompt.getByText(/назначение и его результаты будут потеряны/).waitFor()
    const preview_id = 'replacement'
    replies.push({ ...round(context, 1, 1), preview_id })
    await button(prompt, 'Запустить заново').press('Enter')
    await view.getByText('Попытка прохождения 1 из 3').waitFor()
    assert.deepEqual(calls.at(-2), {
        action: 'close', preview_id: 'first', state_version: 3
    })
    assert.deepEqual(calls.at(-1), calls[0])
    await button(view, 'Завершить попытку').click()
    const finish = dialog(page, 'Завершить попытку?')
    await finish.getByText(/Вопросов без ответа — 1/).waitFor()
    replies.push({ ...outcome(record, 2, 1, 'waiting'), preview_id })
    await button(finish, 'Завершить попытку').click()
    await view.getByText('Промежуточный результат').waitFor()
    await checkHidden()
    await button(view, 'Завершить назначение').click()
    const confirm = dialog(page, 'Завершить назначение?')
    replies.push({ ...outcome(record, 3, 1, 'final'), preview_id })
    await button(confirm, 'Завершить назначение').click()
    await view.getByText('Итог назначения').waitFor()
    await checkHidden()
    await button(view, 'Закрыть').click()
    await close(context)
    assert.equal(calls.at(-1).preview_id, preview_id)
}

async function questionMap(browser) {
    const record = recordForPlayer()
    record.data.schema_version = 2
    record.data.passing_mode = 'percent'
    record.data.attempts = repeatedTest().data.attempts
    const compact = {
        ...nav, show_question_map: false, allow_skip: false, allow_back: false
    }
    const sequential = { ...nav, mode: 'sequential', show_question_map: true }
    record.data.navigation = compact
    const second = record.sections[1].data
    Object.assign(second, {
        schema_version: 2, passing_mode: 'none', navigation: sequential
    })
    const context = await open(browser, record)
    const { view, page, calls, replies } = context
    function position(index, answers = []) {
        const navigation = index < 3 ? compact : sequential
        const current = step(context, index + 1, index, answers, { navigation })
        current.assignment = assignment(record, 1)
        return current
    }

    await page.setViewportSize({ width: 320, height: 640 })
    await go(context, 'Начать', position(0))
    const map = view.getByRole('group', { name: 'Карта вопросов' })
    const jump = view.getByRole('combobox', { name: 'Перейти к вопросу' })
    assert.ok(!await map.isVisible() && await jump.isDisabled())
    await view.getByRole('radio').first().check()
    const options = jump.locator('option:enabled')
    assert.deepEqual(await options.allTextContents(), ['Позиция 2, без ответа'])
    await fit(view)
    replies.push(position(1, [single]))
    await jump.selectOption('2')
    await view.getByText('Чётные числа').waitFor()
    assert.equal(calls.at(-1).position, 2)
    assert.deepEqual(calls.at(-1).answer, single)
    assert.ok(await jump.isDisabled())
    await view.getByRole('checkbox').first().check()
    await view.getByRole('checkbox').last().check()
    assert.deepEqual(await options.allTextContents(), ['Позиция 3, без ответа'])
    const answers = [single, multiple]
    replies.push(position(2, answers))
    await jump.selectOption('3')
    await view.getByRole('textbox').fill(gap.text)
    answers.push(gap)
    await go(context, 'Завершить раздел', position(3, answers))
    assert.ok(!await jump.isVisible())
    assert.equal(await map.getByRole('button').count(), 3)
    assert.equal(await map.locator('button:enabled').count(), 0)
    await button(map, 'Позиция 1, без ответа').waitFor()
    await view.getByRole('textbox').fill('0,5')
    answers.push(number)
    await go(context, 'Далее', position(4, answers))
    const accepted = button(map, 'Позиция 1, есть ответ')
    assert.equal(await accepted.getAttribute('data-answered'), 'true')
    const current = button(map, 'Позиция 2, без ответа')
    assert.equal(await current.getAttribute('aria-current'), 'step')
    const expired = position(5, answers)
    expired.state.section_expired = [false, true, false]
    await go(context, 'Пропустить', expired)
    const timedOut = button(map, 'Позиция 2, без ответа, время истекло')
    assert.equal(await timedOut.getAttribute('data-expired'), 'true')
    assert.equal(await map.locator('button:enabled').count(), 0)
    await fit(view)
    await page.keyboard.press('Escape')
    await button(dialog(page, 'Закрыть предпросмотр?'), 'Закрыть').click()
    await close(context)
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await questionMap(browser)
    console.log('PASS Firefox: компактный выбор и карта вопросов раздела')
    await hiddenAttempts(browser)
    console.log('PASS Firefox: скрытый результат и отказ от текущего назначения')
    await diagnosticAttempts(browser)
    console.log('PASS Firefox: интервал, диагностика и последняя попытка')
    await readyTimeout(browser)
    console.log('PASS Firefox: автоматический итог при истечении срока запуска')
    await repeatedAttempts(browser)
    console.log('PASS Firefox: прохождения, ожидание, лучший результат и разбор')
    await attemptEditors(browser)
    console.log('PASS Firefox: отправка и блокировка всех шести редакторов')
    await attemptLimits(browser)
    console.log('PASS Firefox: двойное нажатие, лимит попыток и запрет перехода')
    await attemptNavigation(browser)
    console.log('PASS Firefox: пропуск, потеря правок и возврат к попытке')
    await attemptRecovery(browser)
    console.log('PASS Firefox: конфликт и обрыв без повторной отправки попытки')
    await largeMatch(browser)
    console.log('PASS Firefox: большой список пар, фокус и повторный выбор')
    await skips(browser)
    console.log('PASS Firefox: запрет пропусков, подтверждение и скрытый итог')
    await timed(browser)
    console.log('PASS Firefox: совпадение сроков теста, раздела и вопроса')
    await hintsAndTimers(browser)
    console.log('PASS Firefox: подсказка, возврат к вопросу и три таймера')
    await hiddenQuestionClock(browser)
    console.log('PASS Firefox: скрытый таймер при возврате на вкладку')
    await delayedStart(browser, 3000, 2)
    await delayedStart(browser, 4000, 5)
    console.log('PASS Firefox: задержка запуска и повторного прохождения')
    await delayedSnapshot(browser, true)
    await delayedSnapshot(browser, false)
    console.log('PASS Firefox: сохранение ввода после долгой подготовки снимка')
    await overlappingClocks(browser)
    console.log('PASS Firefox: истечение срока другой позиции без потери ввода')
    await expireDuringRefresh(browser)
    console.log('PASS Firefox: истечение срока ответа во время фоновой сверки')
    await delayedAttempt(browser)
    console.log('PASS Firefox: истечение времени во время отправки попытки')
    await delayedRecovery(browser)
    console.log('PASS Firefox: задержка state после потери попытки')
    await delayedState(browser)
    console.log('PASS Firefox: срок раздела во время чтения state и ошибка связи')
    await reviewModes(browser)
    console.log('PASS Firefox: все режимы разбора и скрытый результат')
    await recovery(browser)
    console.log('PASS Firefox: обрыв, восстановление позиции и истечение срока')
    await walkthrough(browser)
    console.log('PASS Firefox: шесть типов, переходы, клавиатура и узкий экран')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
