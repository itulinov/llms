// Из корня с переменными из раздела README «Проверки банка вопросов».
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, checkMixedSnapshot, create, prepareBank, publishTest, secondAdmin, seedAssignments
} from './test-e2e-helpers.mjs'
import { extendedQuestionData } from './test-publication-fixtures.mjs'

const title = 'Итоговая проверка'
const threshold = 'Проходной балл (%)'
const duration = 'Длительность (мин.)'
const structure = 'Структура теста'
const map = 'Показывать карту вопросов'
const answerLimit = 'Количество попыток ответа'
const description = '  Текст проверки\nВторая строка  '

function field(scope, name) {
    return scope.getByRole('textbox', { name, exact: true })
}

function combo(scope, name) {
    return scope.getByRole('combobox', { name, exact: true })
}

function row(page, name) {
    return page.getByRole('row', { name, exact: true })
}

function section(card, name) {
    return card.getByRole('region', { name, exact: true })
}

function placement(card, question) {
    return card.getByRole('row').filter({ has: button(card.page(), question.title) })
}

async function checkSimpleRetry(page, sql) {
    const key = randomUUID()
    const body = { name: 'Простой тест' }
    // Клиент отбрасывает тело первого ответа. До повтора идентификаторы
    // записи и автоматического раздела известны только из базы.
    await create(page, 'tests', body, key, true)
    const query = `SELECT t.id, s.id, t.revision, t.updated_at
        FROM tests t JOIN test_sections s ON s.test_id = t.id`
    const before = sql(query)
    assert.ok(before, 'До повтора POST запись должна быть видна в PostgreSQL')
    const card = await create(page, 'tests', body, key)
    assert.equal(sql(query), before)
    assert.equal(sql('SELECT count(*) FROM tests'), '1')
    assert.equal(card.sections.length, 1)
    assert.equal(card.sections[0].name, 'Основной')
    assert.equal(card.status, 'draft')
    assert.equal(card.revision, 2)
    assert.deepEqual(before.split('|').slice(0, 3), [card.id, card.sections[0].id, '2'])
}

// Собираем карточку из таблиц независимо от Go, включая каждое размещение,
// документ JSONB и показатели представления. Временные зоны API и psql различаются.
function checkStored(sql, record) {
    const stored = JSON.parse(sql(`SET jit = off;
        SELECT to_jsonb(t) || to_jsonb(v) || jsonb_build_object('sections', (
            SELECT jsonb_agg((to_jsonb(s) - 'test_id') || jsonb_build_object('items', (
                SELECT coalesce(jsonb_agg(
                    (to_jsonb(i) - 'test_id' - 'section_id') || jsonb_build_object(
                        'question_code', q.code, 'question_title', q.title,
                        'question_status', q.status, 'question_type', q.type,
                        'question_revision', q.revision, 'default_points', q.default_points,
                        'default_max_answer_attempts', coalesce((q.data #>> '{settings,max_attempts}')::int, 1),
                        'effective_points', coalesce(i.points, q.default_points),
                        'points_source', CASE WHEN i.points IS NULL THEN 'question' ELSE 'test' END
                    ) ORDER BY i.sort_order), '[]'::jsonb)
                FROM test_questions i JOIN questions q ON q.id = i.question_id
                WHERE i.section_id = s.id
            )) ORDER BY s.sort_order) FROM test_sections s WHERE s.test_id = t.id
        )) FROM tests t JOIN v_tests v ON t.id = v.id WHERE t.code = 'T-12'`))
    // В карточке режим вложен в data, а незаданные пороги и лимиты
    // могут отсутствовать в JSON. В PostgreSQL эти колонки всегда есть.
    const { warnings, ...actual } = structuredClone(record)
    actual.passing_mode = actual.data.passing_mode
    actual.passing_points ??= null
    for (const part of actual.sections) {
        part.passing_points ??= null
        for (const item of part.items) item.max_answer_attempts ??= null
    }
    for (const key of ['created_at', 'updated_at', 'published_at']) {
        if (stored[key] !== null) {
            assert.equal(Date.parse(actual[key]), Date.parse(stored[key]))
            delete actual[key]
            delete stored[key]
        }
    }
    assert.deepEqual(actual, stored)
}

function history(sql) {
    return sql(`SELECT jsonb_build_array(
        (SELECT jsonb_agg(v ORDER BY id) FROM test_versions v),
        (SELECT jsonb_agg(a ORDER BY id) FROM test_assignments a),
        (SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p),
        (SELECT jsonb_agg(r ORDER BY id) FROM test_assignment_answers r),
        (SELECT jsonb_agg(e ORDER BY id) FROM test_answer_attempts e),
        (SELECT jsonb_agg(c ORDER BY assignment_id, request_id) FROM test_assignment_commands c),
        (SELECT jsonb_agg(s ORDER BY id) FROM v_test_results s))`)
}

async function openTests(page) {
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    return page.locator('dialog[open]').first()
}

async function reopen(page, name = title) {
    await row(page, name).dblclick()
    const card = page.locator('dialog[open]').first()
    await card.getByRole('heading', { name: name + ' — Тест' }).waitFor()
    return card
}

async function save(card, sql, { post = false, close = false } = {}) {
    const page = card.page()
    const method = post ? 'POST' : 'PUT'
    const response = page.waitForResponse(r => r.request().method() === method &&
        /\/api\/admin\/tests(\/[\da-f-]+)?$/.test(r.url()))
    await button(card, close ? 'Сохранить и закрыть' : 'Сохранить').click()
    const result = await response
    assert.equal(result.status(), post ? 201 : 200, await result.text())
    const record = await result.json()
    const request = result.request()
    const body = request.postDataJSON()
    if (post) {
        const key = request.headers()['idempotency-key']
        assert.match(key, /^[\da-f-]{36}$/)
        assert.equal(record.revision, 1 + record.sections_count + record.questions_count)
        // Повторяем также всю карточку из формы, с клиентскими UUID и баллами.
        const repeated = await create(page, 'tests', body, key)
        assert.deepEqual(repeated, record)
        assert.equal(sql('SELECT count(*) FROM tests'), '2')
    } else {
        assert.ok(record.revision > body.revision)
    }
    assert.equal(record.created_by, 'bootstrap')
    assert.deepEqual(record.data, body.data)
    assert.deepEqual(record.sections.map(s => s.id), body.sections.map(s => s.id))
    for (const [index, section] of record.sections.entries()) {
        const expected = body.sections[index]
        // Для наследования клиент отправляет null, Go опускает поле в ответе.
        const data = structuredClone(expected.data)
        if (data.navigation.show_question_map === null) delete data.navigation.show_question_map
        assert.deepEqual(section.data, data)
        assert.deepEqual(section.items.map(i => i.id), expected.items.map(i => i.id))
    }
    checkStored(sql, record)
    if (!close) {
        await card.getByText('Тест сохранён', { exact: true }).waitFor()
    }
    return record
}

async function addQuestions(card, name, questions) {
    await button(section(card, name), '+ Добавить вопросы').click()
    const dialog = card.page().getByRole('dialog', { name: 'Выбор вопросов' })
    for (const { title } of questions) {
        await dialog.getByRole('checkbox', { name: title, exact: true }).check()
    }
    await button(dialog, 'Добавить').click()
    await dialog.waitFor({ state: 'hidden' })
}

async function createBuilder(page, sql, bank) {
    const card = await openTests(page)
    await row(page, 'Простой тест').waitFor()
    await button(page, 'Новая запись').click()
    await field(card, 'Название').fill(title)
    await field(card, 'Код').fill('T-12')
    await combo(card, 'Статус').selectOption('active')
    await button(card, 'Прохождение').click()
    await field(card, duration).fill('0,01')
    await button(card, 'Сохранить').click()
    await card.getByRole('alert').filter({ hasText: /целых секунд/ }).waitFor()
    assert.equal(sql('SELECT count(*) FROM tests'), '1')
    await field(card, duration).fill('1,5')
    await field(card, 'Срок прохождения (дн.)').fill('7')
    await card.locator('input[value="soft"]').check()
    await field(card, 'Количество попыток').fill('3')
    await card.getByLabel('Разрешить улучшение успешного результата').check()
    await combo(card, 'Засчитываемый результат').selectOption('last')
    await card.getByLabel('Заново выбирать случайные вопросы').uncheck()
    await combo(card, 'Единица времени').selectOption('minutes')
    await field(card, 'Интервал между попытками').fill('1,5')
    await button(card, 'Отображение').click()
    await card.getByLabel('Показывать прогресс прохождения').uncheck()
    await button(card, 'Навигация').click()
    await combo(card, 'Переход между вопросами').selectOption('free')
    await card.getByLabel('Разрешить пропуск вопросов').uncheck()
    await combo(card, map).selectOption('true')

    await button(card, 'Основной').click()
    await combo(card, 'Выбор вопросов').selectOption('random')
    await field(card, 'Количество выдаваемых вопросов').fill('2')
    await combo(card, 'Возврат к предыдущим вопросам').selectOption('false')
    await combo(card, 'Пропуск вопросов').selectOption('true')
    await combo(card, map).selectOption('false')
    await combo(card, 'Режим проходного балла').selectOption('percent')
    await field(card, threshold).fill('60,5')
    await field(card, duration).fill('0,75')
    await button(card, '+ Новый раздел').click()
    await field(card, 'Название').fill('Практика')
    await field(card, 'Инструкция перед началом раздела').fill('Решите задачи')
    await combo(card, 'Режим проходного балла').selectOption('points')
    await field(card, 'Порог в баллах').fill('0')
    await button(card, structure).click()
    await addQuestions(card, 'Основной', bank.slice(0, 3))
    await addQuestions(card, 'Практика', bank.slice(3))
    const first = placement(card, bank[0])
    await first.getByRole('checkbox', { name: 'Обязательный' }).check()
    await field(first, 'Баллы').fill('7,4321')
    await field(first, answerLimit).fill('4')
    await field(placement(card, bank[3]), answerLimit).fill('1')

    await button(card, 'Шкалы').click()
    await combo(card, 'Режим проходного балла').selectOption('points')
    // Минимум случайной выборки с обязательным вопросом плюс вся практика.
    await field(card, 'Порог в баллах').fill('12,4321')
    await card.getByLabel('Использовать шкалу оценок').check()
    await card.getByLabel(/Требовать прохождения всех разделов/).check()
    const add = button(card, '+ Добавить границу')
    await add.click()
    await field(card, 'Оценка, граница 1').fill('Повторить')
    await add.click()
    await field(card, 'Процент от, граница 2').fill('90,75')
    await field(card, 'Оценка, граница 2').fill('Отлично')
    await button(card, 'Обратная связь').click()
    await card.getByLabel('Показывать обратную связь по вопросам').check()
    await field(card, 'Сообщение после завершения').fill('Готово')
    await button(card, 'Описание').click()
    await field(card, 'Описание теста').fill(description)
    await field(card, 'Инструкция перед началом прохождения').fill('Прочитайте задания')
    const record = await save(card, sql, { post: true, close: true })
    await card.waitFor({ state: 'hidden' })
    checkCreated(record, bank)
    return record
}

function checkCreated(record, bank) {
    const { data, sections: [main, practice] } = record
    assert.equal(record.updated_by, 'bootstrap')
    assert.equal(record.time_limit_seconds, 90)
    assert.equal(record.completion_period_days, 7)
    assert.equal(record.passing_percent, null)
    assert.equal(record.passing_points, 12.4321)
    assert.equal(record.published_version, null)
    assert.equal(record.selected_questions_count, 5)
    assert.equal(record.can_publish, true)
    assert.equal(data.schema_version, 2)
    assert.equal(data.passing_mode, 'points')
    assert.deepEqual(data.attempts, {
        limit: 3, allow_after_pass: true, interval_seconds: 90,
        result_policy: 'last', reselect_questions: false
    })
    assert.deepEqual(data.navigation, {
        mode: 'free', allow_back: true, allow_skip: false, show_question_map: true
    })
    assert.equal(data.deadline_policy, 'soft')
    assert.equal(data.display.show_progress, false)
    assert.equal(data.results.show_feedback, true)
    assert.equal(data.description, description)
    assert.equal(data.instructions, 'Прочитайте задания')
    assert.equal(data.completion_message, 'Готово')
    assert.deepEqual(data.grading_scale, {
        enabled: true, boundaries: [
            { percent: 0, grade: 'Повторить' }, { percent: 90.75, grade: 'Отлично' }
        ]
    })
    assert.equal(data.require_all_sections, true)
    assert.deepEqual(main.data.navigation, {
        mode: null, allow_back: false, allow_skip: true, show_question_map: false
    })
    assert.equal(main.selection_mode, 'random')
    assert.equal(main.selection_count, 2)
    assert.equal(main.order_mode, 'sequential')
    assert.equal(main.time_limit_seconds, 45)
    assert.equal(main.data.passing_mode, 'percent')
    assert.equal(main.passing_percent, 60.5)
    assert.equal(practice.data.instructions, 'Решите задачи')
    assert.equal(practice.data.passing_mode, 'points')
    assert.equal(practice.passing_points, 0)
    assert.deepEqual(practice.data.navigation, {
        mode: null, allow_back: null, allow_skip: null
    })
    const items = record.sections.flatMap(s => s.items)
    assert.deepEqual(items.map(i => i.question_id), bank.map(q => q.id))
    assert.deepEqual(items.map(i => i.question_type), bank.map(q => q.type))
    assert.deepEqual(items.map(i => i.default_max_answer_attempts), [1, 1, 3, 2, 1, 1])
    assert.deepEqual(items.map(i => i.max_answer_attempts ?? null), [4, null, null, 1, null, null])
    assert.equal(items[0].is_required, true)
    assert.equal(items[0].points, 7.4321)
    assert.equal(items[0].points_source, 'test')
    assert.equal(items[1].points, null)
    assert.equal(items[1].effective_points, bank[1].default_points)
}

async function checkTabs(page, sql, created, bank) {
    await page.reload()
    await openTests(page)
    const card = await reopen(page)
    assert.deepEqual(await admin(page, 'tests/' + created.id), created)
    await button(card, 'Прохождение').click()
    assert.equal(await field(card, duration).inputValue(), '1.5')
    assert.equal(await field(card, 'Количество попыток').inputValue(), '3')
    assert.equal(await field(card, 'Интервал между попытками').inputValue(), '90')
    assert.equal(await combo(card, 'Засчитываемый результат').inputValue(), 'last')
    assert.ok(await card.locator('input[value="soft"]').isChecked())
    assert.ok(await card.getByLabel('Разрешить улучшение успешного результата').isChecked())
    assert.ok(!await card.getByLabel('Заново выбирать случайные вопросы').isChecked())
    await button(card, 'Отображение').click()
    assert.ok(!await card.getByLabel('Показывать прогресс прохождения').isChecked())
    await button(card, 'Навигация').click()
    assert.equal(await combo(card, map).inputValue(), 'true')
    await button(card, 'Обратная связь').click()
    assert.equal(await field(card, 'Сообщение после завершения').inputValue(), 'Готово')
    await button(card, 'Описание').click()
    assert.equal(await field(card, 'Описание теста').inputValue(), description)
    await button(card, 'Практика').click()
    assert.equal(await field(card, 'Порог в баллах').inputValue(), '0')
    await button(card, 'Основной').click()
    assert.equal(await combo(card, 'Пропуск вопросов').inputValue(), 'true')
    assert.equal(await combo(card, 'Возврат к предыдущим вопросам').inputValue(), 'false')
    assert.equal(await combo(card, map).inputValue(), 'false')
    assert.equal(await field(card, threshold).inputValue(), '60.5')
    await button(card, structure).click()
    for (const [index, limit] of [[0, '4'], [2, '3'], [3, '1']]) {
        assert.equal(await field(placement(card, bank[index]), answerLimit).inputValue(), limit)
    }
    await button(card, 'Шкалы').click()
    assert.equal(await field(card, 'Процент от, граница 2').inputValue(), '90.75')
    assert.equal(await field(card, 'Порог в баллах').inputValue(), '12.4321')
    await combo(card, 'Режим проходного балла').selectOption('percent')
    await field(card, threshold).fill('72,25')
    await button(card, 'Разделы').click()
    const group = card.getByRole('row').filter({ hasText: 'Практика' })
    await button(group, 'Переместить выше').click()
    const ordered = await save(card, sql)
    assert.deepEqual(ordered.sections.map(s => s.id), created.sections.map(s => s.id).reverse())
    assert.equal(ordered.passing_percent, 72.25)
    assert.equal(ordered.passing_points, undefined)
    assert.deepEqual(ordered.data.attempts, created.data.attempts)
    return card
}

async function exchange(card, from, to) {
    await button(placement(card, from), 'Заменить').click()
    const dialog = card.page().getByRole('dialog', { name: 'Замена вопроса' })
    await dialog.getByRole('radio', { name: to.title, exact: true }).check()
    await button(dialog, 'Обменять').click()
    await dialog.waitFor({ state: 'hidden' })
}

function checkItems(record, sectionIndex, placements, questions) {
    const rows = record.sections[sectionIndex].items
    assert.deepEqual(rows.map(i => i.question_id), questions.map(q => q.id))
    assert.deepEqual(rows.map(i => i.id), placements.map(i => i.id))
    for (const [index, item] of rows.entries()) {
        assert.equal(item.sort_order, index + 1)
        assert.equal(item.points, placements[index].points)
        assert.equal(item.max_answer_attempts, placements[index].max_answer_attempts)
        assert.equal(item.is_required, placements[index].is_required)
        assert.deepEqual(item.data, placements[index].data)
    }
}

async function checkStructure(card, sql, created, bank) {
    const [a, b, c, d, e, f] = bank
    const [main, practice] = created.sections
    const [one, two, three] = main.items
    const ordered = [one, three, two]
    await button(card, structure).click()
    await button(placement(card, c), 'Переместить выше').click()
    const moved = await save(card, sql)
    checkItems(moved, 1, ordered, [a, c, b])

    await exchange(card, d, a)
    const swapped = await save(card, sql)
    checkItems(swapped, 0, practice.items, [a, e, f])
    checkItems(swapped, 1, ordered, [d, c, b])
    assert.equal(swapped.revision, moved.revision + 4)

    // Два обмена в одном PUT образуют цикл из трёх вопросов в двух разделах.
    await exchange(card, a, d)
    await exchange(card, a, c)
    const cycle = await save(card, sql)
    checkItems(cycle, 0, practice.items, [d, e, f])
    checkItems(cycle, 1, ordered, [c, a, b])
    assert.equal(cycle.revision, swapped.revision + 6)

    await button(card, '+ Новый раздел').click()
    await field(card, 'Название').fill('Задания')
    await button(card, structure).click()
    for (const question of [d, e, f]) {
        const move = combo(placement(card, question), 'Перенести в раздел')
        await move.selectOption({ label: '3. Задания' })
        await button(section(card, 'Задания'), question.title).waitFor()
    }
    await button(card, 'Разделы').click()
    const original = card.getByRole('row').filter({ hasText: 'Практика' })
    await button(original, 'Удалить').click()
    const prompt = card.page().getByRole('dialog', { name: /Удалить раздел/ })
    await prompt.getByText('Раздел не содержит вопросов.').waitFor()
    await button(prompt, 'Удалить').click()
    checkStored(sql, cycle)
    const result = await save(card, sql)
    assert.deepEqual(result.sections.map(s => s.name), ['Основной', 'Задания'])
    assert.equal(result.sections[0].id, main.id)
    assert.notEqual(result.sections[1].id, practice.id)
    checkItems(result, 0, ordered, [c, a, b])
    checkItems(result, 1, practice.items, [d, e, f])
    // Создание, три переноса, смена порядка «Основного», удаление.
    assert.equal(result.revision, cycle.revision + 6)
    return result
}

async function checkNestedCards(card, sql, bank, moved) {
    const page = card.page()
    const [a, b] = bank
    await button(card, structure).click()
    const custom = placement(card, b)
    await field(custom, 'Баллы').fill('4,125')
    const link = button(card, a.title)
    await link.click()
    const nested = page.locator('dialog[open]').nth(1)
    await field(nested, 'Баллы').fill('2,75')
    await button(nested, 'Сохранить и закрыть').click()
    await nested.waitFor({ state: 'hidden' })
    await card.locator('button[data-placement]:focus').waitFor()
    await placement(card, a).locator('input[value="2.75"]').waitFor()
    assert.equal(await field(custom, 'Баллы').inputValue(), '4,125')
    const refreshed = await save(card, sql, { close: true })
    await card.waitFor({ state: 'hidden' })
    assert.equal(refreshed.revision, moved.revision + 1)
    const [, inherited, override] = refreshed.sections[0].items
    assert.equal(inherited.question_revision, a.revision + 1)
    assert.equal(inherited.effective_points, 2.75)
    assert.equal(override.effective_points, 4.125)

    await button(page, 'База вопросов').click()
    await row(page, b.title).dblclick()
    await field(card, 'Заголовок').fill('Правка в родительской карточке')
    await button(card, 'Используется в тестах').click()
    await card.getByRole('cell', { name: '4.125', exact: true }).waitFor()
    await button(card, title).click()
    await button(nested, structure).click()
    await field(placement(nested, b), 'Баллы').fill('5,25')
    const updated = await save(nested, sql, { close: true })
    await nested.waitFor({ state: 'hidden' })
    await card.getByRole('cell', { name: '5.25', exact: true }).waitFor()
    assert.equal(updated.sections[0].items[2].question_revision, b.revision)
    assert.ok(await button(card, title).evaluate(node => node.matches(':focus')))
    await button(card, 'Общие сведения').click()
    assert.equal(await field(card, 'Заголовок').inputValue(), 'Правка в родительской карточке')
    await page.keyboard.press('Escape')
    await button(page, 'Нет').click()
    await card.waitFor({ state: 'hidden' })
    await button(page, 'Тесты').click()
    return updated
}

async function checkEditors(page, editor, sql, previous) {
    const first = await reopen(page)
    await openTests(editor)
    const second = await reopen(editor)
    const local = 'Название из моей редакции'
    const validity = 'Срок действия результата (дн.)'
    await field(first, 'Название').fill(local)
    await button(second, 'Прохождение').click()
    await field(second, validity).fill('365')
    const current = await save(second, sql, { close: true })
    await second.waitFor({ state: 'hidden' })
    assert.equal(current.updated_by, 'editor')
    assert.equal(current.revision, previous.revision + 1)
    const dialog = page.getByRole('dialog', { name: 'Тест был изменён другим пользователем' })
    for (const action of ['Вернуться к редактированию', 'Загрузить актуальную версию']) {
        const response = page.waitForResponse(r => r.request().method() === 'PUT')
        await button(first, 'Сохранить и закрыть').click()
        const conflict = await response
        assert.equal(conflict.status(), 409)
        assert.equal((await conflict.json()).error, 'test_revision_conflict')
        assert.equal(conflict.request().postDataJSON().revision, previous.revision)
        await button(dialog, action).click()
        await dialog.waitFor({ state: 'hidden' })
        if (action === 'Вернуться к редактированию') {
            assert.equal(await field(first, 'Название').inputValue(), local)
            await button(first, 'Прохождение').click()
            assert.equal(await field(first, validity).inputValue(), '')
        }
    }
    await button(first, 'Прохождение').click()
    await first.locator('input[value="365"]').waitFor()
    await button(first, 'Общие сведения').click()
    assert.equal(await field(first, 'Название').inputValue(), title)
    checkStored(sql, current)
    await button(first, 'Закрыть карточку').click()
    await first.waitFor({ state: 'hidden' })
    return current
}

async function editQuestion(editor, question, points, archive) {
    await row(editor, question.title).dblclick()
    const card = editor.locator('dialog[open]').first()
    await field(card, 'Баллы').fill(points)
    if (archive) {
        await combo(card, 'Статус').selectOption('archive')
    }
    await button(card, 'Сохранить и закрыть').click()
    if (archive) {
        const prompt = editor.getByRole('dialog', { name: 'Архивирование вопроса' })
        await prompt.getByText(/используется в 1 тесте/).waitFor()
        await button(prompt, 'Архивировать').click()
    }
    await card.waitFor({ state: 'hidden' })
}

async function checkPlacementData(page, sql) {
    // Сравниваем в PostgreSQL, чтобы JSON.parse не округлил обе стороны.
    const data = '{"schema_version":1,"extra":[9007199254740993,0.1234567890123456789]}'
    const id = sql(`UPDATE test_questions SET data = '${data}'
        WHERE id = (SELECT i.id FROM test_questions i JOIN tests t ON t.id = i.test_id
            WHERE t.code = 'T-12' ORDER BY i.id LIMIT 1) RETURNING id`)
    assert.ok(id)
    const revision = sql("SELECT revision FROM tests WHERE code = 'T-12'")
    const card = await reopen(page)
    await button(card, 'Прохождение').click()
    await field(card, 'Срок действия результата (дн.)').fill('180')
    const updated = await save(card, sql)
    assert.equal(sql(`SELECT data = '${data}'::jsonb FROM test_questions WHERE id = '${id}'`), 't')
    assert.equal(updated.revision, Number(revision) + 1)
    const unchanged = page.waitForResponse(response =>
        response.request().method() === 'PUT' &&
        response.url().endsWith('/api/admin/tests/' + updated.id))
    await button(card, 'Сохранить и закрыть').click()
    const response = await unchanged
    assert.equal(response.status(), 200)
    assert.deepEqual(await response.json(), updated)
    await card.waitFor({ state: 'hidden' })
    assert.equal(sql("SELECT revision FROM tests WHERE code = 'T-12'"), String(updated.revision))
}

async function checkPublished(page, editor, sql, bank, current) {
    const publication = await publishTest(page, current)
    assert.equal(publication.version, 1)
    checkMixedSnapshot(sql, current, publication.version, 3)
    seedAssignments(sql)
    const before = history(sql)
    const groups = JSON.parse(before)
    assert.deepEqual(groups.map(group => group.length), [1, 2, 1, 5, 5, 1, 1])
    const [[version], , [attempt], answers, events, [command], [result]] = groups
    assert.equal(version.source_revision, current.revision)
    assert.equal(result.grade, 'Отлично')
    assert.equal(result.credited_attempt_id, attempt.id)
    assert.equal(command.attempt_id, attempt.id)
    assert.ok(answers.every(answer => answer.attempt_id === attempt.id &&
        events.some(event => event.assignment_answer_id === answer.id)))
    const card = await reopen(page)
    await card.getByText(/Конструктор соответствует последней публикации/).waitFor()
    await button(card, 'Шкалы').click()
    await field(card, threshold).fill('')
    const [a, , c] = bank
    await button(editor, 'База вопросов').click()
    await editQuestion(editor, a, '8,75', true)
    await editQuestion(editor, c, '9,5', false)
    const updated = await admin(page, 'questions/' + c.id)
    assert.deepEqual(updated.data, c.data)
    assert.equal(updated.revision, c.revision + 1)
    const state = sql(`SELECT revision, published_version, has_unpublished_changes,
        has_changed_questions, changed_questions_count, has_archived_questions, can_publish
        FROM v_tests WHERE code = 'T-12'`)
    assert.equal(state, current.revision + '|1|f|t|2|t|f')
    assert.equal(sql(`SELECT count(*) FROM questions WHERE updated_by = 'editor'`), '2')

    const saved = await save(card, sql, { close: true })
    const prompt = page.getByRole('dialog', { name: 'Изменились связанные вопросы' })
    for (const question of [a, c]) {
        assert.ok((await prompt.innerText()).includes(question.title))
    }
    await button(prompt, 'Остаться в карточке').click()
    await button(card, 'Общие сведения').click()
    await card.getByText(/есть неопубликованные изменения/).waitFor()
    await card.getByText(/изменившихся после публикации — 2/).waitFor()
    await card.getByText(/пока не готова к публикации/).waitFor()
    assert.equal(saved.revision, current.revision + 1)
    assert.equal(saved.status, 'active')
    assert.equal(saved.passing_percent, null)
    assert.equal(saved.published_version, 1)
    assert.equal(saved.can_publish, false)
    assert.equal(saved.has_unpublished_changes, true)
    assert.equal(saved.updated_by, 'bootstrap')
    const [custom, inherited] = saved.sections[0].items
    assert.equal(custom.default_points, 9.5)
    assert.equal(custom.effective_points, 7.4321)
    assert.equal(inherited.question_status, 'archive')
    assert.equal(inherited.effective_points, 8.75)
    await button(card, structure).click()
    await placement(card, a).getByText('Архивный').waitFor()
    assert.equal(await field(placement(card, a), 'Баллы').inputValue(), '8.75')
    assert.equal(await field(placement(card, c), 'Баллы').inputValue(), '7.4321')
    assert.equal(history(sql), before)

    // Удаляем размещение, ответ на которое уже есть в завершённом назначении.
    assert.ok(answers.some(answer => answer.item_id === custom.id))
    await button(placement(card, c), 'Удалить').click()
    const incomplete = await save(card, sql, { close: true })
    await card.waitFor({ state: 'hidden' })
    assert.equal(incomplete.status, 'active')
    assert.equal(incomplete.questions_count, 5)
    assert.equal(incomplete.published_at, saved.published_at)
    assert.equal(history(sql), before)
    await reopen(page)
    await button(card, 'Шкалы').click()
    assert.equal(await field(card, threshold).inputValue(), '')
    await button(card, 'Общие сведения').click()
    await combo(card, 'Статус').selectOption('closed')
    const closed = await save(card, sql, { close: true })
    await card.waitFor({ state: 'hidden' })
    assert.equal(closed.status, 'closed')
    assert.equal(closed.published_version, 1)
    assert.equal(history(sql), before)
}

await runAdminE2E(async ({ page, signIn, sql }) => {
    await checkSimpleRetry(page, sql)
    const bank = await prepareBank(page, input => {
        if (input.type === 'gap_fill' || input.type === 'numerical_fill_in_blank') {
            input.data = extendedQuestionData(input)
        }
    })
    const created = await createBuilder(page, sql, bank)
    console.log('Проверены повтор POST, шесть типов вопросов, длительность и баллы')
    const card = await checkTabs(page, sql, created, bank)
    const moved = await checkStructure(card, sql, created, bank)
    console.log('Проверены вкладки, UUID, обмены и перенос с удалением раздела')
    const updated = await checkNestedCards(card, sql, bank, moved)
    const editor = await secondAdmin(page, signIn)
    const current = await checkEditors(page, editor, sql, updated)
    console.log('Проверены вложенные карточки и конфликт двух администраторов')
    await checkPublished(page, editor, sql, bank, current)
    await checkPlacementData(page, sql)
})
if (!process.exitCode) {
    console.log('PASS Firefox E2E: конструктор, публикация, назначения, ответы и результаты')
}
