// Из корня проекта на отдельном стенде PostgreSQL 17 из README.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, changeQuestion, create, learningHistory, prepareBank, revisions,
    secondAdmin, section, seedAssignments
} from './test-e2e-helpers.mjs'

const review = { show_correct_answers: true, show_feedback: true }

function onlyFields(value, allowed) {
    for (const key of Object.keys(value)) {
        assert.ok(allowed.includes(key), 'Лишнее поле проигрывателя ' + key)
    }
}

// Проверяем сам JSON до разбора клиентом. В answer допустим только
// собственный ввод, например текст при возврате на предыдущую позицию.
function checkPlayer(response) {
    onlyFields(response, ['server_time', 'test_deadline', 'section_deadline',
        'preview_id', 'state_version', 'state', 'result'])
    const { state, result } = response
    if (!state) {
        assert.ok(result)
        return
    }
    assert.equal(result, undefined)
    onlyFields(state, ['name', 'display', 'navigation', 'section_number', 'sections_count',
        'section_name', 'section_instructions', 'position', 'section_answered',
        'question_number', 'questions_count', 'answered_count', 'question', 'answer'])
    onlyFields(state.display, ['show_section_name', 'show_question_number',
        'show_progress', 'show_timer'])
    onlyFields(state.navigation, ['mode', 'allow_back', 'allow_skip'])
    const { question, answer } = state
    assert.equal(answer !== null, state.section_answered[state.position - 1])
    onlyFields(question, ['item_id', 'type', 'content', 'options', 'left', 'right', 'max_choices'])
    for (const key of ['options', 'left', 'right']) {
        for (const item of question[key] ?? []) {
            onlyFields(item, ['id', 'text'])
        }
    }
    if (answer !== null) {
        onlyFields(answer, ['option_id', 'option_ids', 'text', 'value', 'pairs', 'ordered_ids'])
        for (const pair of answer.pairs ?? []) {
            onlyFields(pair, ['left_id', 'right_id'])
        }
    }
}

function checkIssued(state, original) {
    const { type, data, content } = original
    const question = state.question
    assert.equal(question.type, type)
    assert.equal(question.content, content)
    function permutation(actual, expected) {
        const byId = (a, b) => a.id.localeCompare(b.id)
        assert.deepEqual(actual.toSorted(byId), expected.toSorted(byId))
    }
    if (type === 'match_item') {
        permutation(question.left, data.answers.map(a => a.left))
        permutation(question.right, data.answers.map(a => a.right))
        assert.equal(question.options, undefined)
    } else if (type === 'gap_fill' || type === 'numerical_fill_in_blank') {
        assert.deepEqual(Object.keys(question).sort(), ['content', 'item_id', 'type'])
    } else {
        const options = data.answers.map(({ id, text }) => ({ id, text }))
        permutation(question.options, options)
        if (type === 'multiple_response') {
            assert.equal(question.max_choices, 2)
            assert.deepEqual(question.options, options)
        }
    }
}

async function preview(page, card, body, expected = 200) {
    const path = 'tests/' + card.id + '/preview'
    const result = await admin(page, path, { method: 'POST', body }, expected)
    if (expected === 200) {
        checkPlayer(result)
    }
    return result
}

function start(page, card, expected) {
    return preview(page, card, { action: 'start', ...revisions(card) }, expected)
}

function send(page, card, current, answer, target, expected) {
    const { preview_id, state_version, state } = current
    const action = target ? 'move' : 'finish'
    const body = { action, preview_id, state_version,
        item_id: state.question.item_id, answer, ...target }
    return preview(page, card, body, expected)
}

async function unavailable(page, card, { preview_id }) {
    const error = await preview(page, card, { action: 'state', preview_id }, 410)
    assert.equal(error.error, 'test_preview_expired')
}

function waitForAction(page, action) {
    return page.waitForResponse(r => r.url().endsWith('/preview') &&
        r.request().postDataJSON().action === action)
}

async function readAction(pending) {
    const response = await pending
    assert.equal(response.status(), 200, await response.text())
    const data = await response.json()
    checkPlayer(data)
    return data
}

async function click(view, label, action = 'move') {
    const pending = waitForAction(view.page(), action)
    await button(view, label).click()
    const response = await readAction(pending)
    if (response.state) {
        const name = response.state.question.content
        await view.getByRole('heading', { name, exact: true }).waitFor()
    } else {
        await view.getByText('Результат предпросмотра').waitFor()
    }
    return response
}

function player(page, name) {
    return page.getByRole('dialog', { name: 'Предпросмотр «' + name + '»' })
}

async function open(page, card) {
    await page.getByRole('row', { name: card.name, exact: true }).dblclick()
    await button(page, 'Предпросмотр').click()
    return player(page, card.name)
}

async function closeCard(page) {
    const card = page.locator('dialog[open]').first()
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
}

async function walkthrough(page, card, bank) {
    const view = await open(page, card)
    const first = await click(view, 'Начать', 'start')
    const { state } = first
    assert.equal(state.questions_count, 6)
    assert.deepEqual(state.navigation, card.data.navigation)
    checkIssued(state, bank[0])
    await view.getByRole('radio', { name: 'Москва' }).check()
    await click(view, 'Позиция 3, без ответа')
    const text = '  МЕТР\n(М)  '
    await view.getByRole('textbox').fill(text)
    const multiple = await click(view, 'Назад')
    checkIssued(multiple.state, bank[1])
    for (const name of ['2', '4']) {
        await view.getByRole('checkbox', { name }).check()
    }
    assert.ok(await view.getByRole('checkbox', { name: '3' }).isDisabled())
    const gap = await click(view, 'Далее')
    checkIssued(gap.state, bank[2])
    assert.deepEqual(gap.state.answer, { text })
    assert.equal(await view.getByRole('textbox').inputValue(), text)

    const number = await click(view, 'Завершить раздел')
    checkIssued(number.state, bank[3])
    assert.deepEqual(number.state.navigation, {
        mode: 'sequential', allow_skip: false, allow_back: false
    })
    assert.equal(await button(view, 'Пропустить').count(), 0)
    assert.ok(await button(view, 'Далее').isDisabled())
    await view.getByRole('textbox').fill('0,333332')
    const match = await click(view, 'Далее')
    checkIssued(match.state, bank[4])
    assert.equal(await button(view, 'Назад').count(), 0)
    // Одинаковый текст «Россия» с разными UUID подходит обоим городам.
    const [moscow, kazan, paris] = bank[4].data.answers
    for (const [left, right] of [[moscow, kazan], [kazan, moscow], [paris, paris]]) {
        const field = view.getByRole('combobox', { name: left.left.text })
        await field.selectOption(right.right.id)
    }
    const order = await click(view, 'Далее')
    checkIssued(order.state, bank[5])
    if (order.state.question.options[0].text !== 'Минута') {
        await button(view, 'Переместить вверх «Минута»').click()
    }
    const { result } = await click(view, 'Завершить тест', 'finish')
    assert.equal(result.score, 8.5)
    assert.equal(result.max_score, 8.5)
    assert.equal(result.score_percent, 100)
    assert.equal(result.is_passed, true)
    const answers = result.sections.flatMap(s => s.review)
    assert.deepEqual(answers.map(a => a.is_correct), Array(6).fill(true))
    await view.getByText('Тест пройден', { exact: true }).waitFor()
    assert.equal(await view.getByText('Правильный ответ').count(), 6)

    const again = await click(view, 'Пройти ещё раз', 'start')
    assert.notEqual(again.preview_id, first.preview_id)
    checkIssued(again.state, bank[0])
    assert.equal(again.state.answered_count, 0)
    await unavailable(page, card, first)
    await page.keyboard.press('Escape')
    const prompt = page.getByRole('dialog', { name: 'Закрыть предпросмотр?' })
    await button(prompt, 'Закрыть').click()
    await view.waitFor({ state: 'hidden' })
    await unavailable(page, card, again)
    await closeCard(page)
}

async function newTest(page, sql, question) {
    const name = 'Предпросмотр при создании'
    await button(page, 'Новая запись').click()
    const field = page.getByRole('textbox', { name: 'Название', exact: true })
    await field.fill(name)
    await page.getByRole('textbox', { name: 'Проходной балл (%)' }).fill('50')
    await button(page, 'Структура теста').click()
    await button(page, '+ Добавить вопросы').click()
    await page.getByRole('checkbox', { name: question.title }).check()
    await button(page, 'Добавить').click()
    await button(page, 'Общие сведения').click()
    const prompt = page.getByRole('dialog', {
        name: 'Сохранить изменения перед предпросмотром?'
    })
    const before = sql('SELECT count(*) FROM tests')
    await button(page, 'Предпросмотр').click()
    await button(prompt, 'Отмена').click()
    assert.equal(await field.inputValue(), name)
    assert.equal(sql('SELECT count(*) FROM tests'), before)
    await button(page, 'Предпросмотр').click()
    const saved = page.waitForResponse(r => r.url().endsWith('/api/admin/tests') &&
        r.request().method() === 'POST')
    await button(prompt, 'Сохранить и продолжить').click()
    const response = await saved
    assert.equal(response.status(), 201)
    const card = await response.json()
    assert.equal(card.published_version, null)
    const view = player(page, name)
    const first = await click(view, 'Начать', 'start')
    assert.equal(first.state.question.item_id, card.sections[0].items[0].id)
    assert.equal(first.state.questions_count, 1)
    await button(view, 'Завершить тест').click()
    const finish = page.getByRole('dialog', { name: 'Завершить тест?' })
    await finish.getByText(/Вопросов без ответа — 1/).waitFor()
    const pending = waitForAction(page, 'finish')
    await button(finish, 'Завершить тест').click()
    const { result } = await readAction(pending)
    assert.equal(result.score, 0)
    assert.equal(result.is_passed, false)
    await view.getByText('Тест не пройден', { exact: true }).waitFor()
    await page.keyboard.press('Escape')
    await view.waitFor({ state: 'hidden' })
    await closeCard(page)
}

async function wrongAnswers(page, card, bank) {
    const [choice, multiple, , , match, order] = bank.map(q => q.data.answers)
    let current = await start(page, card)
    current = await send(page, card, current, { option_id: choice[1].id }, { position: 2 })
    const tooMany = { option_ids: multiple.map(option => option.id) }
    const limit = await send(page, card, current, tooMany, { position: 3 }, 400)
    assert.equal(limit.field, 'answer.option_ids')
    const odd = { option_ids: [multiple[1].id] }
    current = await send(page, card, current, odd, { position: 3 })
    current = await send(page, card, current, { text: 'секунда' }, { next_section: true })
    const outside = { value: 0.333335 }
    const jump = await send(page, card, current, outside, { position: 3 }, 400)
    assert.equal(jump.field, 'position')
    const skip = await send(page, card, current, null, { position: 2 }, 400)
    assert.equal(skip.field, 'answer')
    current = await send(page, card, current, outside, { position: 2 })
    const pairs = match.map((pair, i) => ({
        left_id: pair.left.id, right_id: match[2 - i].right.id
    }))
    const back = await send(page, card, current, { pairs }, { position: 1 }, 400)
    assert.equal(back.field, 'position')
    current = await send(page, card, current, { pairs }, { position: 3 })
    const reversed = { ordered_ids: order.map(o => o.id).reverse() }
    const { result } = await send(page, card, current, reversed)
    const answers = result.sections.flatMap(s => s.review)
    assert.deepEqual(answers.map(a => a.is_correct), Array(6).fill(false))
    assert.equal(result.score, 0)
    assert.equal(result.is_passed, false)
}

async function sample(page, bank) {
    const part = section(bank, 1, {
        selection_mode: 'random', selection_count: 7, order_mode: 'random'
    })
    part.items[2].is_required = true
    const invalid = await create(page, 'tests', {
        name: 'Недостаточно вопросов', passing_percent: 75, sections: [part]
    })
    assert.equal(invalid.can_publish, false)
    const error = await start(page, invalid, 400)
    assert.equal(error.field, 'sections[0].selection_count')
    const valid = section(bank, 1, {
        selection_mode: 'random', selection_count: 3, order_mode: 'random'
    })
    valid.items[2].is_required = true
    const card = await create(page, 'tests', {
        name: 'Выборка', passing_percent: 75, sections: [valid],
        data: { schema_version: 1, results: review }
    })
    // У двух допустимых вариантов может совпасть порядок вопросов.
    for (let attempt = 0; attempt < 3; attempt++) {
        const issued = new Set()
        let current = await start(page, card)
        for (let position = 1; position <= 3; position++) {
            const { state } = current
            assert.equal(state.questions_count, 3)
            assert.equal(state.position, position)
            const item = state.question.item_id
            const index = valid.items.findIndex(i => i.id === item)
            assert.ok(index >= 0)
            checkIssued(state, bank[index])
            issued.add(item)
            const target = position < 3 ? { position: position + 1 } : null
            current = await send(page, card, current, null, target)
        }
        assert.equal(issued.size, 3)
        assert.ok(issued.has(valid.items[2].id))
        const answers = current.result.sections[0].review
        assert.deepEqual(answers.map(a => a.item_id), [...issued])
        for (const answer of answers) {
            assert.equal(answer.answer, null)
            assert.equal(answer.is_correct, null)
            assert.equal(answer.feedback, 'Пропущено')
        }
    }
}

async function thresholds(page, bank) {
    const grading_scale = { enabled: true, boundaries: [
        { percent: 0, grade: 'Повторить' }, { percent: 75, grade: 'Зачёт' }
    ] }
    // При 74,999 % и 75 % на экране одинаковые 75 %, но пороги
    // прохождения и границы шкалы сравниваются до округления.
    for (const [points, missed, requireAll, passed] of [
        [7.4999, 2.5001, false, false],
        [7.5, 2.5, false, true],
        [7.5, 2.5, true, false]
    ]) {
        const first = section([bank[3]], 1, { passing_percent: 75 })
        const second = section([bank[2]], 2, { passing_percent: 50 })
        first.items[0].points = points
        second.items[0].points = missed
        const card = await create(page, 'tests', {
            name: 'Граница ' + points + ' ' + requireAll, passing_percent: 75,
            sections: [first, second],
            data: { schema_version: 1, grading_scale, require_all_sections: requireAll }
        })
        const current = await start(page, card)
        const next = await send(page, card, current, { value: 0.333334 }, { next_section: true })
        const { result } = await send(page, card, next, null)
        assert.equal(result.score, points)
        assert.equal(result.max_score, 10)
        assert.equal(result.score_percent, 75)
        assert.equal(result.grade, points < 7.5 ? 'Повторить' : 'Зачёт')
        assert.deepEqual(result.sections.map(s => s.is_passed), [true, false])
        assert.equal(result.is_passed, passed)
    }
}

async function resultSettings(page, choice) {
    const answer = { option_id: choice.data.answers[0].id }
    for (const results of [
        { ...review, show_result: false },
        { show_correct_answers: true },
        { show_feedback: true },
        {}
    ]) {
        const card = await create(page, 'tests', {
            name: 'Показ результата', passing_percent: 75, sections: [section([choice])],
            data: { schema_version: 1, results, completion_message: 'Готово' }
        })
        const current = await start(page, card)
        const { result } = await send(page, card, current, answer)
        const repeated = await preview(page, card, {
            action: 'state', preview_id: current.preview_id
        })
        assert.deepEqual(repeated.result, result)
        if (results.show_result === false) {
            assert.deepEqual(result, { completion_message: 'Готово' })
            continue
        }
        const part = result.sections[0]
        if (results.show_correct_answers || results.show_feedback) {
            const expected = { ...current.state.question }
            if (results.show_correct_answers) {
                Object.assign(expected, { answer, is_correct: true, correct_answers: [answer] })
            }
            if (results.show_feedback) {
                expected.feedback = choice.data.feedback.correct
            }
            assert.deepEqual(part.review, [expected])
        } else {
            assert.equal(part.review, undefined)
        }
        assert.doesNotMatch(JSON.stringify(result), /"comment"|"grading"|"tolerance"|"data"/)
    }
}

async function deadlines(page, bank) {
    const card = await create(page, 'tests', {
        name: 'Проверка таймера', passing_percent: 75, time_limit_seconds: 5,
        sections: [section([bank[0]], 1, { time_limit_seconds: 2 }), section([bank[1]], 2)]
    })
    await page.reload()
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    const view = await open(page, card)
    // Реальные часы сервера. Проигрыватель сам запрашивает state на обеих границах.
    const transition = waitForAction(page, 'state')
    const first = await click(view, 'Начать', 'start')
    const next = await readAction(transition)
    const end = waitForAction(page, 'state')
    assert.ok(Date.parse(next.server_time) >= Date.parse(first.section_deadline))
    assert.equal(next.state.section_number, 2)
    assert.equal(next.state.answered_count, 0)
    assert.equal(next.state_version, first.state_version + 1)
    assert.equal(next.test_deadline, first.test_deadline)
    const late = await send(page, card, first, {
        option_id: bank[0].data.answers[0].id
    }, { next_section: true }, 409)
    assert.equal(late.error, 'test_preview_state_conflict')
    const done = await readAction(end)
    assert.ok(Date.parse(done.server_time) >= Date.parse(first.test_deadline))
    assert.equal(done.result.score, 0)
    assert.equal(done.result.is_passed, false)
    await view.getByText('Тест не пройден', { exact: true }).waitFor()
    await page.keyboard.press('Escape')
    await view.waitFor({ state: 'hidden' })
    await closeCard(page)
}

async function editDuringPreview(page, editor, gap) {
    const card = await create(page, 'tests', {
        name: 'Запущенное прохождение', passing_percent: 100, sections: [section([gap])]
    })
    const before = await start(page, card)
    const data = structuredClone(gap.data)
    data.answers = [{ id: randomUUID(), text: 'Секунда' }]
    data.grading = { case_sensitive: true, trim_spaces: false }
    const changed = await changeQuestion(editor, gap, {
        content: 'Назовите единицу времени с заглавной буквы.', default_points: 5, data
    })
    const conflict = await start(page, card, 409)
    assert.equal(conflict.error, 'test_question_revision_conflict')
    const same = await preview(page, card, { action: 'state', preview_id: before.preview_id })
    assert.deepEqual(same.state, before.state)
    const old = await send(page, card, same, { text: '  МЕТР  ' })
    assert.equal(old.result.score, gap.default_points)
    assert.equal(old.result.is_passed, true)
    const latest = await admin(page, 'tests/' + card.id)
    for (const text of ['секунда', ' Секунда ', 'Секунда']) {
        const next = await start(page, latest)
        assert.notEqual(next.preview_id, before.preview_id)
        checkIssued(next.state, changed)
        const { result } = await send(page, latest, next, { text })
        assert.equal(result.max_score, 5)
        assert.equal(result.is_passed, text === 'Секунда')
    }
}

async function expireSession(page, editor, signIn, sql, card) {
    const current = await start(page, card)
    await unavailable(editor, card, current)
    const changed = sql(`UPDATE auth_sessions SET created_at = now() - interval '1 hour',
        expires_at = now() - interval '1 second'
        WHERE account_id = (SELECT id FROM accounts WHERE login = 'bootstrap') RETURNING 1`)
    assert.equal(changed, '1')
    await preview(page, card, { action: 'state', preview_id: current.preview_id }, 401)
    const signedIn = await signIn()
    await unavailable(signedIn, card, current)
    const fresh = await start(signedIn, card)
    assert.notEqual(fresh.preview_id, current.preview_id)
    await preview(signedIn, card, {
        action: 'close', preview_id: fresh.preview_id, state_version: fresh.state_version
    }, 204)
    await unavailable(signedIn, card, fresh)
}

function preparePreviewQuestion(question) {
    if (question.type === 'gap_fill') {
        question.data.answers.push({ id: randomUUID(), text: 'метр\n(м)' })
    }
    // Две одинаковые страны и одна отличающаяся дают также неверный вариант.
    if (question.type === 'match_item') {
        question.data.answers.push({
            id: randomUUID(),
            left: { id: randomUUID(), text: 'Париж' },
            right: { id: randomUUID(), text: 'Франция' }
        })
    }
}

await runAdminE2E(async ({ page, signIn, sql }) => {
    const bank = await prepareBank(page, preparePreviewQuestion)
    const editor = await secondAdmin(page, signIn)
    const navigation = { mode: 'sequential', allow_back: false, allow_skip: false }
    const card = await create(page, 'tests', {
        name: 'Пробный тест', passing_percent: 75,
        data: { schema_version: 1, navigation: { mode: 'free' }, results: review },
        sections: [section(bank.slice(0, 3)), section(bank.slice(3), 2, {
            data: { schema_version: 1, navigation }
        })]
    })
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    const empty = learningHistory(sql)
    await walkthrough(page, card, bank)
    await newTest(page, sql, bank[0])
    assert.equal(sql('SELECT count(*) FROM test_versions'), '0')
    assert.equal(learningHistory(sql), empty)
    console.log('Проверены прохождение до публикации, новый тест и отмена записи')

    // Сверим также непустые публикации, результаты и статистику после всех запусков.
    await create(page, 'tests/' + card.id + '/publish', {
        ...revisions(card), expected_published_version: null
    }, randomUUID())
    seedAssignments(sql)
    const versions = 'SELECT jsonb_agg(v ORDER BY id) FROM test_versions v'
    const published = sql(versions)
    const history = learningHistory(sql)
    assert.deepEqual(JSON.parse(history).map(rows => rows.length), [2, 6, 1, 6])
    await wrongAnswers(page, card, bank)
    await sample(page, bank)
    await thresholds(page, bank)
    await resultSettings(page, bank[0])
    console.log('Проверены ошибки, пропуски, выборки, пороги и настройки показа результата')
    await deadlines(page, bank)
    await editDuringPreview(page, editor, bank[2])
    const latest = await admin(page, 'tests/' + card.id)
    await expireSession(page, editor, signIn, sql, latest)
    assert.equal(sql(versions), published)
    assert.equal(learningHistory(sql), history)
})
if (!process.exitCode) {
    console.log('PASS Firefox E2E: предпросмотр, таймеры, снимок, сессия и неизменность статистики')
}
