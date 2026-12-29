// Из корня после установки зависимостей Admin и Playwright Firefox:
// source .env.questions-pg17 && node tests/questions-e2e.mjs
import assert from 'node:assert/strict'
import { button, runAdminE2E } from './admin-e2e.mjs'
import { extendedQuestionData, questionExamples } from './test-publication-fixtures.mjs'

const title = 'Города России'
const content = 'Какой город является столицей России?\nВыберите один вариант.'
const questionUUID = /^[a-f\d]{8}-[a-f\d]{4}-8[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/
const answerUUID = /^[a-f\d]{8}-[a-f\d]{4}-4[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/

function readQuestion(sql) {
    const rows = JSON.parse(sql(`SELECT coalesce(json_agg(q), '[]') FROM (
        SELECT id, revision, created_by, updated_by, code, title, type,
               content, default_points, status, data FROM questions
    ) q`))
    assert.equal(rows.length, 1, 'После сохранения должна остаться одна запись')
    return rows[0]
}

function addPlacement(sql, override = false) {
    const test = override ? "('Т02', 'История')" : "('Т01', 'География')"
    const points = override ? '5' : 'NULL'
    const inserted = sql(`WITH added AS (
            INSERT INTO tests(code, name) VALUES ${test} RETURNING id
        ), section AS (
            INSERT INTO test_sections(test_id, name, sort_order)
            SELECT id, 'Столицы', 1 FROM added RETURNING test_id, id
        )
        INSERT INTO test_questions(test_id, section_id, question_id, sort_order, points)
        SELECT s.test_id, s.id, q.id, 1, ${points}
        FROM section s CROSS JOIN questions q WHERE q.status = 'active'
        RETURNING question_id`)
    assert.match(inserted, questionUUID)
}

async function openBank(page) {
    await button(page, 'Тестирование').click()
    await button(page, 'База вопросов').click()
}

function questionUI(page) {
    const card = page.getByRole('dialog').first()
    const field = name => {
        const role = ['Статус', 'Тип'].includes(name) ? 'combobox' : 'textbox'
        return card.getByRole(role, { name, exact: true })
    }
    const group = i => card.getByRole('group', { name: 'Ответ ' + i, exact: true })
    const answer = i => group(i).getByRole('textbox', { name: 'Ответ', exact: true })
    const correct = i => group(i).getByRole('radio', { name: 'Правильный ответ' })
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const saved = card.getByText('Вопрос сохранён')
    const row = page.getByRole('row', { name: title, exact: true })
    const empty = page.getByText('Записей не найдено.')
    const search = page.getByRole('textbox', { name: 'Поиск', exact: true })
    return { card, field, group, answer, correct, save, finish, saved, row, empty, search }
}

const addAnswer = {
    multiple_choice: 'Добавить ответ', multiple_response: 'Добавить ответ',
    gap_fill: 'Добавить допустимый ответ', numerical_fill_in_blank: 'Добавить значение',
    match_item: 'Добавить пару', order: 'Добавить элемент'
}

// Один набор ожидаемых значений для ввода и повторного чтения с сервера.
async function extendedFields(ui, question, edit) {
    const { card, field } = ui
    const { type, data } = question
    async function value(input, expected) {
        if (edit) await input.fill(String(expected))
        assert.equal(await input.inputValue(), String(expected))
    }
    async function select(input, expected) {
        if (edit) await input.selectOption(expected)
        assert.equal(await input.inputValue(), expected)
    }
    async function check(input, expected) {
        if (edit) await input.setChecked(expected)
        assert.equal(await input.isChecked(), expected)
    }
    await select(field('Тип'), type)
    await select(field('Статус'), 'active')
    await value(field('Заголовок'), question.title)
    await value(field('Вопрос'), question.content)
    for (const [index, answer] of data.answers.entries()) {
        if (edit) await button(card, addAnswer[type]).click()
        const group = ui.group(index + 1)
        const text = name => group.getByRole('textbox', { name, exact: true })
        if (answer.operator) {
            if (edit && type === 'numerical_fill_in_blank' && answer.operator !== 'tolerance') {
                await text('Допустимое отклонение').fill('')
            }
            await select(group.getByRole('combobox', { name: 'Условие' }), answer.operator)
        }
        if (type === 'numerical_fill_in_blank') {
            const range = answer.operator === 'range'
            await value(text(range ? 'От' : 'Значение'), answer.value)
            if (range) await value(text('До'), answer.upper_bound)
            if (answer.operator === 'tolerance') {
                await value(text('Допустимое отклонение'), answer.tolerance)
            }
        } else if (type === 'match_item') {
            await value(text('Левый элемент'), answer.left.text)
            await value(text('Правый элемент'), answer.right.text)
        } else if (type === 'order' || type === 'gap_fill') {
            await value(text(type === 'order' ? 'Элемент' : 'Допустимый ответ'), answer.text)
        } else {
            await value(text('Ответ'), answer.text)
            const role = type === 'multiple_choice' ? 'radio' : 'checkbox'
            await check(group.getByRole(role, { name: 'Правильный ответ' }), answer.is_correct)
        }
    }
    if (type === 'multiple_response') {
        await value(field('Максимальное количество выбираемых вариантов ответа'),
            data.settings.max_choices)
    }
    await button(card, 'Дополнительно').click()
    if ('shuffle_answers' in data.settings) {
        await check(card.getByLabel('Перемешивать варианты'), data.settings.shuffle_answers)
    }
    await value(field('Количество попыток ответа'), data.settings.max_attempts)
    await value(field('Ограничение времени ответа в секундах'), data.settings.time_limit_seconds)
    await value(field('Подсказка'), data.hint)
    await value(field('Обратная связь при правильном ответе'), data.feedback.correct)
    await value(field('Обратная связь при неправильном ответе'), data.feedback.incorrect)
    await value(field('Объяснение правильного ответа'), data.feedback.explanation)
    await value(field('Комментарий'), data.comment)
}

// UUID создаёт форма, у пар свои UUID есть также у обеих сторон.
function checkFormData(actual, expected) {
    const ids = new Set()
    function withID(item, source) {
        assert.match(source.id, answerUUID)
        assert.ok(!ids.has(source.id))
        ids.add(source.id)
        return { ...item, id: source.id }
    }
    const answers = expected.answers.map((answer, i) => {
        const source = actual.answers[i]
        const row = withID(answer, source)
        if (answer.left) {
            row.left = withID(answer.left, source.left)
            row.right = withID(answer.right, source.right)
        }
        return row
    })
    assert.deepEqual(actual, { ...expected, answers })
}

async function checkExtendedBank(page, sql, ui) {
    await button(ui.card, 'Закрыть карточку').click()
    await ui.search.fill('')
    const questions = questionExamples()
    assert.deepEqual(new Set(questions.map(q => q.type)), new Set(Object.keys(addAnswer)))
    for (const question of questions) {
        question.data = extendedQuestionData(question)
        await button(page, 'Новая запись').click()
        await extendedFields(ui, question, true)
        const pending = page.waitForResponse(r => r.url().endsWith('/api/admin/questions') &&
            r.request().method() === 'POST')
        await ui.finish.click()
        const response = await pending
        assert.equal(response.status(), 201, await response.text())
        const submitted = response.request().postDataJSON().data
        checkFormData(submitted, question.data)
        const saved = await response.json()
        assert.deepEqual(saved.data, submitted)
        await ui.card.waitFor({ state: 'hidden' })
        const row = page.getByRole('row', { name: question.title, exact: true })
        assert.equal(await row.getAttribute('data-record-id'), saved.id)
        const read = () => sql(`SELECT jsonb_build_array(type, status, revision, data)
            FROM questions WHERE id = '${saved.id}'`)
        const stored = read()
        assert.deepEqual(JSON.parse(stored), [question.type, 'active', 1, saved.data])
        await row.dblclick()
        await ui.card.getByRole('heading', { name: question.title + ' — Вопрос' }).waitFor()
        await extendedFields(ui, question, false)
        await button(ui.card, 'Закрыть карточку').click()
        await ui.card.waitFor({ state: 'hidden' })
        assert.equal(read(), stored)
    }
}

async function createDraft(ui, sql) {
    const { card, field, answer, save, finish, saved } = ui
    await field('Код').fill('00042')
    await field('Заголовок').fill(title)
    await save.click()
    await saved.waitFor()
    const created = readQuestion(sql)
    assert.match(created.id, questionUUID)
    const expected = {
        id: created.id, revision: 1, created_by: 'bootstrap', updated_by: 'bootstrap',
        code: '00042', title, type: 'multiple_choice', status: 'draft',
        content: null, default_points: 1,
        data: {
            schema_version: 1, answers: [], settings: { shuffle_answers: false },
            grading: {}, feedback: { correct: '', incorrect: '' }, comment: ''
        }
    }
    assert.deepEqual(created, expected)

    const texts = ['Москв', 'Казань']
    for (const [i, text] of texts.entries()) {
        await button(card, 'Добавить ответ').click()
        await answer(i + 1).fill(text)
    }
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    const updated = readQuestion(sql)
    const ids = updated.data.answers.map(a => a.id)
    assert.equal(new Set(ids).size, 2)
    expected.data.answers = texts.map((text, i) => {
        assert.match(ids[i], answerUUID)
        return { id: ids[i], text, is_correct: false }
    })
    expected.revision = 2
    assert.deepEqual(updated, expected)
    return expected
}

async function findQuestion(ui, query, label, id) {
    // Сначала исключаем совпадение со старой выдачей во время задержки поиска.
    await ui.row.waitFor()
    await ui.search.fill('Отсутствующая запись')
    await ui.empty.waitFor()
    await ui.search.fill(query)
    await ui.row.getByRole('img', { name: label, exact: true }).waitFor()
    assert.equal(await ui.row.getAttribute('data-record-id'), id)
}

async function reopen(ui, expected) {
    const { row, card, field, answer, correct } = ui
    assert.equal(await row.getAttribute('data-record-id'), expected.id)
    await row.dblclick()
    await card.getByRole('heading', { name: title + ' — Вопрос' }).waitFor()
    assert.equal(await button(card, 'bootstrap').count(), 2)
    assert.equal(await field('Статус').inputValue(), expected.status)
    assert.equal(await field('Баллы').inputValue(), String(expected.default_points))
    assert.equal(await field('Код').inputValue(), expected.code)
    assert.equal(await field('Вопрос').inputValue(), expected.content ?? '')
    for (const [i, item] of expected.data.answers.entries()) {
        assert.equal(await answer(i + 1).inputValue(), item.text)
        assert.equal(await correct(i + 1).isChecked(), item.is_correct)
    }
}

async function activate(ui, sql, expected) {
    const { field, answer, correct, finish, card } = ui
    await field('Вопрос').fill(content)
    await answer(1).fill('Москва')
    await answer(2).fill('  Казань  ')
    await field('Статус').selectOption('active')
    await finish.click()
    await card.getByRole('alert').filter({ hasText: 'Отметьте один правильный ответ' })
        .waitFor()
    assert.equal(await correct(1).getAttribute('aria-invalid'), 'true')
    assert.deepEqual(readQuestion(sql), expected)

    await correct(1).check()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    expected.content = content
    expected.data.answers[0].text = 'Москва'
    expected.data.answers[0].is_correct = true
    expected.data.answers[1].text = '  Казань  '
    expected.status = 'active'
    expected.revision = 3
    assert.deepEqual(readQuestion(sql), expected)
}

async function checkUsage(card, points, withOverride = false) {
    await button(card, 'Используется в тестах').click()
    const count = withOverride ? 2 : 1
    await card.getByText('Количество связанных тестов — ' + count, { exact: true }).waitFor()
    const table = card.getByRole('table', { name: 'Используется в тестах' })
    const cells = [
        'Т01', 'География', 'Столицы', String(points), 'Из вопроса', 'Черновик'
    ]
    if (withOverride) {
        cells.push('Т02', 'История', 'Столицы', '5', 'Из теста', 'Черновик')
    }
    assert.deepEqual(await table.getByRole('cell').allTextContents(), cells)
    await button(card, 'Общие сведения').click()
}

async function checkConcurrentEdit(page, ui, sql, expected) {
    const local = 'Правка во время изменения баллов'
    await ui.answer(2).fill(local)
    const tab = await page.context().newPage()
    try {
        await tab.goto(page.url())
        await openBank(tab)
        const editor = questionUI(tab)
        await reopen(editor, expected)
        await editor.field('Баллы').fill('2,75')
        await editor.save.click()
        await editor.saved.waitFor()
        expected.default_points = 2.75
        expected.revision = 4
        assert.deepEqual(readQuestion(sql), expected)
        await checkUsage(editor.card, expected.default_points)
    } finally {
        await tab.close()
    }

    const conflict = page.getByRole('dialog', {
        name: 'Вопрос был изменён другим пользователем'
    })
    await ui.finish.click()
    await button(conflict, 'Вернуться к редактированию').click()
    assert.equal(await ui.answer(2).inputValue(), local)
    assert.equal(await ui.field('Баллы').inputValue(), '1')
    assert.deepEqual(readQuestion(sql), expected)

    await ui.finish.click()
    await button(conflict, 'Загрузить актуальную версию').click()
    await ui.card.locator('[data-field="default_points"][value="2.75"]').waitFor()
    assert.equal(await ui.answer(2).inputValue(), expected.data.answers[1].text)
    assert.deepEqual(readQuestion(sql), expected)
}

async function checkAdditionalSettings(ui, sql, expected) {
    const { card, field, save, saved, finish } = ui
    const additional = button(card, 'Дополнительно')
    const shuffle = card.getByRole('checkbox', { name: 'Перемешивать варианты' })
    const time = field('Ограничение времени ответа в секундах')
    const hint = '  Вспомните название реки.\n\nОна протекает через город.  '
    const feedback = {
        correct: 'Верно!\nЭто Москва.',
        incorrect: 'Посмотрите на карту.',
        explanation: '  Москва — столица России.\n\nГород стоит на Москве-реке.  '
    }
    const comment = 'Для методиста\nПроверить перед публикацией'
    const values = [
        ['Количество попыток ответа', '3'],
        ['Подсказка', hint],
        ['Обратная связь при правильном ответе', feedback.correct],
        ['Обратная связь при неправильном ответе', feedback.incorrect],
        ['Объяснение правильного ответа', feedback.explanation],
        ['Комментарий', comment]
    ]

    const updatedContent = 'Назовите столицу России.\nВыберите один вариант.'
    await field('Вопрос').fill(updatedContent)
    await additional.click()
    await shuffle.check()
    await time.fill('75')
    for (const [label, value] of values) {
        await field(label).fill(value)
    }
    await save.click()
    await saved.waitFor()
    expected.revision++
    expected.content = updatedContent
    expected.data = {
        ...expected.data, schema_version: 2, hint, feedback, comment,
        settings: {
            shuffle_answers: true, max_attempts: 3, time_limit_seconds: 75
        }
    }
    assert.deepEqual(readQuestion(sql), expected)
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
    await findQuestion(ui, 'название реки', 'Черновик', expected.id)
    await reopen(ui, expected)
    await additional.click()
    assert.ok(await shuffle.isChecked())
    assert.equal(await time.inputValue(), '75')
    for (const [label, value] of values) {
        assert.equal(await field(label).inputValue(), value, label)
    }
    assert.deepEqual(readQuestion(sql), expected)

    await time.fill('')
    await button(card, 'Общие сведения').click()
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    expected.revision++
    expected.data.settings.time_limit_seconds = null
    assert.deepEqual(readQuestion(sql), expected)
    await reopen(ui, expected)
    await additional.click()
    assert.equal(await time.inputValue(), '')
    assert.deepEqual(readQuestion(sql), expected)
}

async function checkStatusChanges(page, ui, sql, expected) {
    const { field, save, saved, finish, card, row, search, empty } = ui
    const status = field('Статус')
    const archive = page.getByRole('dialog', { name: 'Архивирование вопроса' })
    await status.selectOption('archive')
    await finish.click()
    await archive.getByText(/используется в 1 тесте\./).waitFor()
    await button(archive, 'Отмена').click()
    await archive.waitFor({ state: 'hidden' })
    assert.equal(await status.inputValue(), 'active')
    assert.deepEqual(readQuestion(sql), expected)

    await status.selectOption('archive')
    await finish.click()
    await archive.getByText(/используется в 1 тесте\./).waitFor()
    // Пока открыт диалог, меняется только состав тестов, редакция вопроса та же.
    addPlacement(sql, true)
    await button(archive, 'Архивировать').click()
    await archive.getByText(/используется в 2 тестах\./).waitFor()
    assert.deepEqual(readQuestion(sql), expected)
    await button(archive, 'Архивировать').click()
    await card.waitFor({ state: 'hidden' })
    expected.status = 'archive'
    expected.revision = 5
    assert.deepEqual(readQuestion(sql), expected)
    await findQuestion(ui, 'Архивный', 'Архивный', expected.id)
    await reopen(ui, expected)
    await status.selectOption('active')
    await save.click()
    await saved.waitFor()
    expected.status = 'active'
    expected.revision = 6
    assert.deepEqual(readQuestion(sql), expected)
    await button(card, 'Закрыть карточку').click()
    await empty.waitFor()
    await search.fill(expected.code)
    await row.getByRole('img', { name: 'Активный' }).waitFor()
    await reopen(ui, expected)

    await status.selectOption('draft')
    await finish.click()
    const draft = page.getByRole('dialog', { name: 'Перевод вопроса в черновик' })
    await draft.getByText(/используется в 2 тестах\./).waitFor()
    await button(draft, 'Перевести в черновик').click()
    await card.waitFor({ state: 'hidden' })
    expected.status = 'draft'
    expected.revision = 7
    assert.deepEqual(readQuestion(sql), expected)
    await row.getByRole('img', { name: 'Черновик' }).waitFor()
    await reopen(ui, expected)
    await checkUsage(card, expected.default_points, true)
}

await runAdminE2E(async ({ page, sql }) => {
    await openBank(page)
    const ui = questionUI(page)
    await ui.empty.waitFor()
    await button(page, 'Новая запись').click()
    const expected = await createDraft(ui, sql)
    await findQuestion(ui, 'Казань', 'Черновик', expected.id)
    await page.reload()
    await openBank(page)
    await reopen(ui, expected)
    console.log('Проверены повторная запись черновика, поиск по ответу и открытие')
    await activate(ui, sql, expected)
    addPlacement(sql)
    await ui.row.getByRole('img', { name: 'Активный' }).waitFor()
    await reopen(ui, expected)
    await checkUsage(ui.card, 1)
    await checkConcurrentEdit(page, ui, sql, expected)
    console.log('Проверены активация, баллы и конфликт редакций в двух вкладках')
    await checkStatusChanges(page, ui, sql, expected)
    console.log('Проверены повторное подтверждение и оба источника баллов')
    await checkAdditionalSettings(ui, sql, expected)
    console.log('Проверены настройки обеих вкладок и снятие лимита времени')
    await checkExtendedBank(page, sql, ui)
    console.log('Проверены создание и чтение шести типов версии 2, условия и настройки')
})
if (!process.exitCode) {
    console.log('PASS Firefox E2E: черновик, активация, архив, восстановление и возврат в черновик')
}
