import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createElement } from '../admin/node_modules/react/index.js'
import { renderToStaticMarkup } from '../admin/node_modules/react-dom/server.js'
import { CardSession } from '../admin/src/App/useCardSession.js'
import {
    addAnswer,
    changeAnswer,
    getQuestionTypes,
    moveAnswer,
    newAnswerId,
    parseAnswerNumber,
    removeAnswer
} from '../admin/src/Questions/answers.js'
import {
    getNumericOperatorLabels,
    getOperatorPrompt,
    getTextOperatorLabels
} from '../admin/src/Questions/conditions.js'
import {
    getTypeChange,
    getTypeWarningByLoss
} from '../admin/src/Questions/conversion.js'
import {
    checkQuestionResponse,
    getQuestionBody,
    getQuestionDraft,
    getQuestionFlagsByType,
    getQuestionOptionsByType,
    getQuestionState,
    getUsageMessage,
    isQuestionChanged,
    newQuestion
} from '../admin/src/Questions/helpers.js'
import { saveQuestion } from '../admin/src/Questions/questionSave.js'
import { useQuestion } from '../admin/src/Questions/useQuestion.js'
import { useQuestionAnswers } from '../admin/src/Questions/useQuestionAnswers.js'
import { useQuestionError } from '../admin/src/Questions/useQuestionError.js'
import { useQuestionUsage } from '../admin/src/Questions/useQuestionUsage.js'
import { structureApi } from '../admin/src/structure-api.js'

function savedRecord(question, revision = 1) {
    const time = '2026-12-22T10:00:00Z'
    return {
        ...question, id: 'a', revision,
        answers_count: question.data.answers.length, tests_count: 0,
        created_at: time, updated_at: time, created_by: null, updated_by: null
    }
}

test('Примеры README сохраняются через форму без изменения документа', () => {
    const readme = readFileSync(new URL('../README.md', import.meta.url), 'utf8')
    const examples = readme.matchAll(/^```json question\r?\n(.+?)^```\r?$/gms)
    const types = []
    for (const [, raw] of examples) {
        const body = JSON.parse(raw)
        types.push(body.type)
        const record = savedRecord(structuredClone(body))
        checkQuestionResponse(record, record.id)
        const draft = getQuestionDraft(record)
        assert.deepEqual(getQuestionBody(draft, newQuestion()), body, body.type)
        assert.deepEqual(getQuestionBody(draft, record), {
            ...body, revision: record.revision
        }, body.type)
    }
    assert.deepEqual(types.sort(), Object.values(getQuestionTypes()).sort())
})

test('README согласует переход на версию 2 и повторную запись', () => {
    const path = new URL('../README.md', import.meta.url)
    const readme = readFileSync(path, 'utf8')
    const pattern = /^```json question-v2 ([a-z-]+)\r?\n(.+?)^```\r?$/gms
    const names = []
    for (const [, name, raw] of readme.matchAll(pattern)) {
        names.push(name)
        const body = JSON.parse(raw)
        assert.equal(body.data.schema_version, 2)
        const record = savedRecord(body)
        checkQuestionResponse(record, record.id)
        const draft = getQuestionDraft(record)
        const update = getQuestionBody(draft, record)
        assert.deepEqual(update, { ...body, revision: 1 })

        // В новой карточке до первой записи формат остаётся исходным.
        draft.data.schema_version = 1
        const initial = newQuestion()
        const created = getQuestionBody(draft, initial)
        assert.deepEqual(created, body)
    }
    names.sort()
    assert.deepEqual(names, ['number', 'text'])
})

test('Новый вопрос получает собственный пустой документ версии 1', () => {
    const { createKey, ...record } = newQuestion()
    assert.match(createKey, uuidV4)
    const expected = {
        code: '', title: '', type: 'multiple_choice', status: 'draft',
        content: '', default_points: 1,
        data: {
            schema_version: 1,
            answers: [],
            settings: { shuffle_answers: false },
            grading: {},
            feedback: { correct: '', incorrect: '' },
            comment: ''
        }
    }
    assert.deepEqual(record, expected)
    record.data.settings.shuffle_answers = true
    record.data.answers.push({})
    record.data.feedback.correct = 'Верно'
    const { createKey: next, ...another } = newQuestion()
    assert.notEqual(createKey, next)
    assert.deepEqual(another, expected)
    assert.deepEqual(getQuestionOptionsByType('multiple_response'), {
        settings: { shuffle_answers: false, max_choices: null }, grading: {}
    })
    assert.deepEqual(getQuestionOptionsByType('gap_fill'), {
        settings: {}, grading: { case_sensitive: false, trim_spaces: true }
    })
    for (const type of ['numerical_fill_in_blank', 'match_item', 'order']) {
        const options = getQuestionOptionsByType(type)
        assert.deepEqual(options, { settings: {}, grading: {} })
    }
})

test('POST и PUT включают только поля формы и ожидаемую редакцию', () => {
    const initial = newQuestion()
    const draft = getQuestionDraft(initial)
    draft.title = 'Новый вопрос'
    const post = getQuestionBody(draft, initial)
    const { createKey, ...fields } = initial
    assert.deepEqual(post, {
        ...fields, code: null, content: null, title: draft.title
    })

    const record = {
        ...post, id: 'id', revision: 27, answers_count: 0, tests_count: 5,
        created_at: '2026-12-22T12:00:00Z', created_by: 'admin',
        updated_at: '2026-12-22T15:00:00Z', updated_by: 'editor'
    }
    const original = getQuestionDraft(record)
    assert.deepEqual(original, draft)
    const content = '  Строка 1\nСтрока 2  '
    const edited = { ...original, code: '0001', content }
    const put = getQuestionBody(edited, record)
    assert.deepEqual(put, { ...post, code: '0001', content, revision: 27 })
    assert.equal(isQuestionChanged(original, edited), true)
    assert.equal(isQuestionChanged(original, draft), false)
    const copy = structuredClone(draft)
    copy.data.comment = 'Черновик'
    assert.equal(isQuestionChanged(original, copy), true)
    copy.data.comment = ''
    assert.equal(isQuestionChanged(original, copy), false)
})

function setupSave(t, count = 5) {
    const saved = {
        ...savedRecord(newQuestion(), 7), title: 'Вопрос',
        status: 'active', tests_count: count
    }
    const card = { ...getQuestionDraft(saved), status: 'archive' }
    const calls = []
    const replies = []
    const prompts = []
    const ask = prompt => {
        prompts.push(prompt)
        return true
    }
    const { signal } = new AbortController()
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        assert.equal(url, '/api/admin/questions/a')
        const body = options.body && JSON.parse(options.body)
        calls.push({ method: options.method, body })
        const reply = replies.shift()
        assert.ok(reply, 'Лишний запрос')
        if (reply instanceof Error) {
            throw reply
        }
        return reply
    })
    const params = { card, saved, ask, signal }
    return { params, calls, prompts, replies }
}

function confirmStatus(count) {
    const error = 'question_status_confirmation_required'
    return Response.json({ error, tests_count: count }, { status: 409 })
}

test('Подтверждение нужно только при выходе из активного статуса', async t => {
    const { params, calls, prompts, replies } = setupSave(t)
    const statuses = ['active', 'draft', 'archive']
    for (const from of statuses) {
        for (const to of statuses) {
            params.saved.status = from
            params.card.status = to
            const record = { ...params.saved, status: to, revision: 8 }
            replies.push(Response.json(record))
            const result = await saveQuestion(params)
            assert.deepEqual(result, { record, written: true })
            const required = from === 'active' && to !== from
            const expected = required ? { tests_count: 5 } : undefined
            assert.equal(prompts.length, Number(required))
            prompts.length = 0
            const { body, method } = calls.pop()
            assert.equal(method, 'PUT')
            assert.equal(body.revision, 7)
            assert.deepEqual(body.confirmation, expected)
        }
    }
})

test('Каждое новое число размещений требует подтверждения', async t => {
    const { params, calls, prompts, replies } = setupSave(t, 0)
    const record = {
        ...params.saved, status: 'archive', tests_count: 0, revision: 8
    }
    replies.push(confirmStatus(1), confirmStatus(11), Response.json(record))
    const result = await saveQuestion(params)
    assert.deepEqual(result, { record, written: true })
    assert.equal(prompts.length, 2)
    assert.match(prompts[0].message, /в 1 тесте\./)
    assert.match(prompts[1].message, /в 11 тестах\./)
    const initial = getQuestionBody(params.card, params.saved)
    assert.deepEqual(calls.map(call => call.body), [
        initial,
        { ...initial, confirmation: { tests_count: 1 } },
        { ...initial, confirmation: { tests_count: 11 } }
    ])
    assert.equal(params.saved.revision, 7)
    assert.equal(params.card.confirmation, undefined)
})

test('Отмена повторного предупреждения не отправляет ещё один PUT', async t => {
    const { params, calls, replies } = setupSave(t)
    params.card.status = 'draft'
    params.card.data = { ...params.card.data, comment: 'Локальная правка' }
    const before = structuredClone(params.card)
    replies.push(confirmStatus(9))
    params.ask = prompt => {
        assert.equal(prompt.confirm, 'Перевести в черновик')
        return !prompt.message.includes('9 тестах')
    }
    const result = await saveQuestion(params)
    assert.deepEqual(result, { restoreStatus: true })
    assert.equal(calls.length, 1)
    assert.deepEqual(params.card, before)
})

test('Некорректный счётчик HTTP 409 не вызывает повторную запись', async t => {
    const { params, calls, prompts, replies } = setupSave(t, 0)
    for (const count of [undefined, '1', 0, -1, 0.5]) {
        replies.push(confirmStatus(count))
        await assert.rejects(saveQuestion(params), { status: 409 })
    }
    assert.equal(calls.length, 5)
    assert.deepEqual(prompts, [])
})

test('Оборванный HTTP 201 повторяется с прежним ключом только для POST', async t => {
    const saved = newQuestion()
    const card = { ...getQuestionDraft(saved), title: 'Пробный вопрос' }
    const body = getQuestionBody(card, saved)
    const record = savedRecord(body)
    const { signal } = new AbortController()
    const responses = [
        new Response('{"id":', { status: 201 }),
        Response.json(record, { status: 201 }),
        Response.json({ ...record, revision: 2 })
    ]
    const fetch = t.mock.method(globalThis, 'fetch', async () => responses.shift())
    await assert.rejects(saveQuestion({ saved, card, signal }), /прочитать ответ/)
    const result = await saveQuestion({ saved, card, signal })
    assert.deepEqual(result, { record, written: true })
    await saveQuestion({ saved: result.record, card, signal })
    const calls = fetch.mock.calls.map(call => call.arguments[1])
    assert.deepEqual(calls.map(call => call.method), ['POST', 'POST', 'PUT'])
    assert.deepEqual(calls.map(call => call.headers['Idempotency-Key']),
        [saved.createKey, saved.createKey, undefined])
    assert.equal(calls[0].body, calls[1].body)
    assert.ok(!('createKey' in body))
})

test('После потери ответа POST правки не понижают версию записи', async t => {
    const saved = questionWithAnswers('gap_fill')
    const card = getQuestionDraft(saved)
    card.title = 'Создание'
    const id = newAnswerId()
    card.data.answers = [{ id, operator: 'contains', text: 'пример' }]
    const post = getQuestionBody(card, saved)
    const record = savedRecord(post)
    record.id = newAnswerId()
    const conflict = { error: 'question_creation_conflict', id: record.id }
    const replies = [
        new Response('{', { status: 201 }),
        Response.json(conflict, { status: 409 }),
        Response.json(record)
    ]
    const fetch = t.mock.method(globalThis, 'fetch', async () => replies.shift())
    const { signal } = new AbortController()
    await assert.rejects(saveQuestion({ saved, card, signal }), /прочитать/)
    const restored = getQuestionState(saved, card)
    const edited = restored.draft
    edited.data.answers = [{ id, operator: 'eq', text: 'правка' }]
    const retry = { saved: restored.saved, card: edited, signal }
    const result = await saveQuestion(retry)
    assert.deepEqual(result, { record, written: false, keepDraft: true })
    const next = getQuestionState(result.record, edited)
    assert.equal(next.draft.data.schema_version, 2)
    assert.deepEqual(next.draft.data.answers, edited.data.answers)
    const body = getQuestionBody(next.draft, next.saved)
    assert.equal(body.revision, 1)
    assert.equal(body.data.schema_version, 2)
    assert.deepEqual(body.data.answers, edited.data.answers)
    const updated = { ...record, ...body, revision: 2 }
    replies.push(Response.json(updated))
    const params = { saved: next.saved, card: next.draft, signal }
    const put = await saveQuestion(params)
    assert.deepEqual(put, { record: updated, written: true })
    const calls = fetch.mock.calls.map(call => call.arguments[1])
    const methods = calls.map(call => call.method)
    const keys = calls.map(call => call.headers['Idempotency-Key'])
    assert.deepEqual(methods, ['POST', 'POST', 'GET', 'PUT'])
    const key = saved.createKey
    assert.deepEqual(keys, [key, key, undefined, undefined])
    const sent = JSON.parse(calls[3].body)
    assert.deepEqual(sent, body)
})

test('После обрыва связи правки и UUID сохраняются до явного повтора', async t => {
    const { params, calls, prompts, replies } = setupSave(t)
    const answers = addAnswer(params.card.type, [])
    answers[0].text = 'Новая строка\nответа'
    params.card.data = { ...params.card.data, answers }
    const before = structuredClone(params.card)
    const updated = {
        ...params.saved, ...getQuestionBody(before, params.saved),
        revision: 8, answers_count: answers.length
    }
    replies.push(new TypeError('Нет связи'), Response.json(updated))
    await assert.rejects(saveQuestion(params), /Нет связи/)
    assert.equal(calls.length, 1)
    assert.equal(params.saved.revision, 7)
    assert.deepEqual(params.card, before)
    const result = await saveQuestion(params)
    assert.deepEqual(result, { record: updated, written: true })
    assert.equal(prompts.length, 2)
    assert.equal(calls.length, 2)
    assert.deepEqual(calls[1], calls[0])
    assert.deepEqual(calls[1].body.data.answers, answers)
})

test('Конфликт после подтверждения не перезаписывает вопрос', async t => {
    const { params, calls, replies } = setupSave(t)
    const conflict = { error: 'question_revision_conflict' }
    const stale = () => Response.json(conflict, { status: 409 })
    const before = structuredClone(params.card)
    const newer = { ...params.saved, title: 'Актуальный вопрос', revision: 9 }
    replies.push(stale(), stale(), Response.json({ ...newer, id: 'b' }))
    const cancel = prompt => prompt.confirm === 'Архивировать'
    const result = await saveQuestion({ ...params, ask: cancel })
    assert.deepEqual(result, {})
    assert.equal(calls.length, 1)
    await assert.rejects(saveQuestion(params), /прочитать карточку/)
    assert.deepEqual(params.card, before)
    assert.equal(params.saved.revision, 7)
    replies.push(stale(), Response.json(newer))
    const reload = await saveQuestion(params)
    assert.deepEqual(reload, { record: newer, written: false })
    assert.deepEqual(calls.map(call => call.method),
        ['PUT', 'PUT', 'GET', 'PUT', 'GET'])
})

test('Конфликт версии 2 сохраняет правки до успешной перезагрузки', async t => {
    const { params, calls, replies } = setupSave(t, 0)
    const saved = extendedQuestion('gap_fill')
    const card = getQuestionDraft(saved)
    card.data.hint = 'Моя правка'
    params.saved = saved
    params.card = card
    const before = structuredClone(card)
    const conflict = { error: 'question_revision_conflict' }
    const stale = () => Response.json(conflict, { status: 409 })
    const newer = structuredClone(saved)
    newer.revision++
    newer.data.hint = 'Чужая правка'
    const broken = structuredClone(newer)
    delete broken.data.feedback.explanation
    const old = savedRecord(questionWithAnswers(saved.type), newer.revision)
    replies.push(
        Response.json(old), stale(), stale(), Response.json(broken),
        stale(), Response.json(newer)
    )
    await assert.rejects(saveQuestion(params), /версию вопроса/)
    const cancelled = await saveQuestion({ ...params, ask: () => false })
    assert.deepEqual(cancelled, {})
    await assert.rejects(saveQuestion(params), /прочитать карточку/)
    assert.deepEqual(card, before)
    const reload = await saveQuestion(params)
    assert.deepEqual(reload, { record: newer, written: false })
    const methods = calls.map(call => call.method)
    assert.deepEqual(methods, ['PUT', 'PUT', 'PUT', 'GET', 'PUT', 'GET'])
    for (const { body } of calls) {
        if (body) {
            assert.equal(body.data.hint, before.data.hint)
            assert.equal(body.revision, saved.revision)
        }
    }
})

test('Баллы проверяются до потери точности при записи JSON', () => {
    const record = newQuestion()
    const draft = getQuestionDraft(record)
    for (const [source, expected] of [
        ['0,0001', 0.0001], [' 1.25 ', 1.25], ['99999999,9999', 99999999.9999]
    ]) {
        draft.default_points = source
        const body = getQuestionBody(draft, record)
        assert.equal(body.default_points, expected)
    }
    for (const source of [
        '', '0', '-1', '0.00001', '100000000', '1.00000000000000001', '0x10'
    ]) {
        draft.default_points = source
        assert.throws(() => getQuestionBody(draft, record), /баллы/, source)
    }
})

test('Повреждённая или чужая карточка не заменяет черновик', () => {
    const record = savedRecord(newQuestion())
    checkQuestionResponse(record, 'a')
    checkQuestionResponse({ ...record, code: null, content: null }, 'a')
    for (const changes of [
        { id: 'b' }, { revision: 0 }, { data: null }, { title: null },
        { created_at: 'вчера' }, { updated_at: null }, { updated_by: {} },
        { created_by: 7 }, { answers_count: 1 }, { tests_count: '0' },
        { code: 123 }, { code: undefined }, { content: [] }, { content: undefined },
        { type: ['multiple_choice'] }, { status: ['draft'] },
        { type: 'unknown' }, { status: 'unknown' }, { default_points: '2' },
        { data: { ...record.data, schema_version: 3 } },
        { data: { ...record.data, schema_version: 2 } },
        { data: { ...record.data, answers: {} } },
        { data: { ...record.data, settings: [] } },
        { data: { ...record.data, settings: { shuffle_answers: 'false' } } },
        { data: { ...record.data, grading: [] } },
        { data: { ...record.data, feedback: { correct: [], incorrect: null } } },
        { data: { ...record.data, feedback: { correct: '' } } }
    ]) {
        const response = { ...record, ...changes }
        assert.throws(() => checkQuestionResponse(response, 'a'), /карточку/)
    }
})

test('Карточка должна содержать настройки своего типа', () => {
    for (const [type, group, field] of [
        ['multiple_choice', 'settings', 'shuffle_answers'],
        ['multiple_response', 'settings', 'max_choices'],
        ['gap_fill', 'grading', 'case_sensitive'],
        ['gap_fill', 'grading', 'trim_spaces']
    ]) {
        const record = savedRecord(questionWithAnswers(type))
        checkQuestionResponse(record, 'a')
        record.data[group][field] = '1'
        assert.throws(() => checkQuestionResponse(record, 'a'), /карточку/)
        delete record.data[group][field]
        assert.throws(() => checkQuestionResponse(record, 'a'), /карточку/)
    }
})

test('Нельзя открыть повреждённые ответы как пустые поля', () => {
    const id = newAnswerId()
    for (const [type, answer] of [
        ['multiple_choice', { id, text: '', is_correct: 'false' }],
        ['gap_fill', null],
        ['numerical_fill_in_blank', { id, value: '1', tolerance: 0 }],
        ['match_item', { id, left: { id: newAnswerId(), text: 'Москва' } }],
        ['order', { id, text: {} }],
        ['order', { id, text: 'Элемент', correct_order: '1' }]
    ]) {
        const question = questionWithAnswers(type)
        question.data.answers = [answer]
        const record = savedRecord(question)
        assert.throws(() => checkQuestionResponse(record, 'a'), /карточку/)
    }
})

test('Изменение общих полей оставляет ответы и настройки неизменными', () => {
    const record = newQuestion()
    const { data } = record
    data.settings.shuffle_answers = true
    data.answers.push({
        id: '06c2fdf4-50e1-4b9e-852d-372355b38308',
        text: 'Москва', is_correct: true
    })
    const draft = getQuestionDraft(record)
    draft.title = 'Столица'
    const body = getQuestionBody(draft, record)
    assert.deepEqual(body.data, data)
})

const uuidV4 = /^[a-f\d]{8}-[a-f\d]{4}-4[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/

test('UUID ответа использует randomUUID и поддерживает HTTP без него', t => {
    const native = t.mock.method(crypto, 'randomUUID')
    assert.match(newAnswerId(), uuidV4)
    assert.equal(native.mock.callCount(), 1)
    const source = { getRandomValues: bytes => bytes.fill(255) }
    const fallback = newAnswerId(source)
    assert.equal(fallback, 'ffffffff-ffff-4fff-bfff-ffffffffffff')
})

const initialAnswers = [
    ['multiple_choice', { text: '', is_correct: false }],
    ['multiple_response', { text: '', is_correct: false }],
    ['gap_fill', { operator: 'eq', text: '' }],
    ['numerical_fill_in_blank', {
        operator: 'tolerance', value: '', tolerance: '0'
    }],
    ['match_item', { left: { text: '' }, right: { text: '' } }],
    ['order', { text: '', correct_order: 1 }]
]

for (const [type, initial] of initialAnswers) {
    test(type + ' сохраняет UUID при изменении порядка и удалении', () => {
        const one = addAnswer(type, [])
        const two = addAnswer(type, one)
        const three = addAnswer(type, two)
        const ids = three.map(answer => answer.id)
        const first = structuredClone(one[0])
        delete first.id
        if (type === 'match_item') {
            delete first.left.id
            delete first.right.id
            for (const pair of three) {
                ids.push(pair.left.id, pair.right.id)
            }
        }
        assert.deepEqual(first, initial)
        for (const id of ids) {
            assert.match(id, uuidV4)
        }
        assert.equal(new Set(ids).size, ids.length)
        const before = structuredClone(three)
        assert.equal(moveAnswer(type, three, 0, -1), three)
        assert.equal(moveAnswer(type, three, 2, 1), three)
        const up = moveAnswer(type, three, 2, -1)
        const down = moveAnswer(type, up, 0, 1)
        const remaining = removeAnswer(type, down, 1)
        assert.deepEqual(three, before)
        assert.deepEqual(remaining.map(a => a.id), [ids[2], ids[1]])
        if (type === 'order') {
            for (const items of [one, two, three, up, down, remaining]) {
                items.forEach((a, i) => assert.equal(a.correct_order, i + 1))
            }
        } else {
            assert.deepEqual(remaining, [three[2], three[1]])
        }
    })
}

test('Добавление элемента исправляет пропуски в порядке черновика', () => {
    const saved = [{ id: newAnswerId(), text: 'Начало', correct_order: 0 }]
    const answers = addAnswer('order', saved)
    assert.deepEqual(answers.map(answer => answer.correct_order), [1, 2])
    assert.equal(answers[0].id, saved[0].id)
    assert.equal(saved[0].correct_order, 0)
})

test('Активация ранжирования использует видимый порядок без перестановки', () => {
    const saved = questionWithAnswers('order')
    saved.data.answers = [
        { id: newAnswerId(), text: 'Первый', correct_order: 0 },
        { id: newAnswerId(), text: 'Второй', correct_order: 4 }
    ]
    const draft = getQuestionDraft(saved)
    draft.status = 'active'
    const body = getQuestionBody(draft, saved)
    assert.deepEqual(body.data.answers, [
        { ...saved.data.answers[0], correct_order: 1 },
        { ...saved.data.answers[1], correct_order: 2 }
    ])
    assert.deepEqual(saved.data.answers.map(item => item.correct_order), [0, 4])
})

for (const type of ['multiple_choice', 'multiple_response']) {
    test(type + ' сохраняет правильность вместе с текстом и UUID', () => {
        const one = addAnswer(type, [])
        const two = addAnswer(type, one)
        const text = '  <b>Текст</b>\n**ответ**  '
        const edited = changeAnswer(type, two, 1, 'text', text)
        const first = changeAnswer(type, edited, 0, 'is_correct', true)
        const both = changeAnswer(type, first, 1, 'is_correct', true)
        const moved = moveAnswer(type, both, 1, -1)
        assert.deepEqual(moved, [
            { ...two[1], text, is_correct: true },
            { ...two[0], is_correct: type === 'multiple_response' }
        ])
        assert.equal(first[0].is_correct, true)
        assert.equal(first[1].is_correct, false)
        assert.equal(two[1].text, '')
    })
}

test('Редактирование пары сохраняет обе стороны и их UUID', () => {
    const type = 'match_item'
    const initial = addAnswer(type, [])
    const left = changeAnswer(type, initial, 0, 'left', 'Москва')
    const right = changeAnswer(type, left, 0, 'right', '  Россия\nРФ ')
    const [pair] = initial
    assert.deepEqual(right[0], {
        id: pair.id,
        left: { id: pair.left.id, text: 'Москва' },
        right: { id: pair.right.id, text: '  Россия\nРФ ' }
    })
    assert.equal(pair.left.text, '')
    assert.equal(left[0].right.text, '')
})

function questionWithAnswers(type) {
    const record = newQuestion()
    const options = getQuestionOptionsByType(type)
    return { ...record, type, data: { ...record.data, ...options } }
}

function extendedQuestion(type, answers = []) {
    const record = questionWithAnswers(type)
    record.title = 'Условие'
    record.data = {
        ...record.data, schema_version: 2, answers,
        settings: {
            ...record.data.settings, max_attempts: 1, time_limit_seconds: null
        },
        hint: '',
        feedback: { correct: '', incorrect: '', explanation: '' }
    }
    return savedRecord(record, 4)
}

test('Карточка восстанавливает только свой черновик с исходной редакцией', () => {
    const saved = extendedQuestion('gap_fill')
    const draft = getQuestionDraft(saved)
    draft.data.settings.time_limit_seconds = '1,'
    draft.data.hint = 'Первая строка\nВторая'
    const restored = { entity: 'questions', page: 'additional', saved, draft }
    let model
    function Card() {
        model = useQuestion({})
        return null
    }
    function render(snapshot) {
        const value = { restored: snapshot }
        const card = createElement(Card)
        renderToStaticMarkup(createElement(CardSession.Provider, { value }, card))
    }
    render(restored)
    assert.equal(model.page, 'additional')
    assert.equal(model.dirty, true)
    assert.equal(model.saved, saved)
    assert.deepEqual(model.card, draft)
    assert.equal(saved.data.settings.time_limit_seconds, null)
    render({ ...restored, entity: 'tests' })
    assert.equal(model.page, 'general')
    assert.equal(model.dirty, false)
    assert.equal(model.saved.id, undefined)
    assert.equal(model.card.data.hint, '')
})

test('Редактор передаёт потерю верхней границы и источник подтверждения', () => {
    const id = newAnswerId()
    const range = { id, operator: 'range', value: -1, upper_bound: 0 }
    const saved = extendedQuestion('numerical_fill_in_blank', [range])
    const card = getQuestionDraft(saved)
    const changes = []
    let actions
    function Editor() {
        actions = useQuestionAnswers(card, (...args) => changes.push(args))
        return null
    }
    renderToStaticMarkup(createElement(Editor))
    const select = { name: 'operator', value: 'eq' }
    actions.change(0, { target: select, currentTarget: select })
    const [[next, prompt, origin]] = changes
    assert.equal(origin, select)
    assert.match(prompt.message, /«До»/)
    assert.deepEqual(next.answers, [{ id, operator: 'eq', value: '-1' }])
    assert.equal(card.data.answers[0].upper_bound, '0')
    select.value = 'range'
    actions.change(0, { target: select, currentTarget: select })
    assert.deepEqual(changes[1], [{ answers: card.data.answers }, null, select])
})

test('Путь ошибки находит операнд в нужной строке и общие настройки', () => {
    const pages = []
    let validation
    function Form() {
        validation = useQuestionError(page => pages.push(page))
        return null
    }
    renderToStaticMarkup(createElement(Form))
    const upper = { closest: () => ({ dataset: { page: 'general' } }) }
    const row = {
        querySelector: key => key === '[name="upper_bound"]' ? upper : null
    }
    const attempts = {
        name: 'max_attempts', closest: () => ({ dataset: { page: 'additional' } })
    }
    validation.form.current = {
        querySelector: key => key === '[data-answer-index="1"]' ? row : null,
        querySelectorAll: () => [attempts]
    }
    validation.reportError({ field: 'data.answers[1].upper_bound' })
    validation.reportError({ field: 'data.settings.max_attempts' })
    assert.deepEqual(pages, ['general', 'additional'])
})

test('До сохранения вопроса связанные тесты не загружаются', () => {
    function Usage({ record }) {
        const { list } = useQuestionUsage({ record })
        assert.equal(list.busy, Boolean(record.id))
        return getUsageMessage(record.id, list)
    }
    const fresh = createElement(Usage, { record: newQuestion() })
    assert.match(renderToStaticMarkup(fresh), /Сохраните вопрос/)
    const record = extendedQuestion('order')
    assert.equal(renderToStaticMarkup(createElement(Usage, { record })), '')
    assert.match(getUsageMessage(record.id, { total: 3 }), /3$/)
    assert.match(getUsageMessage(record.id, { total: 0 }), /не используется/)
})

test('Флаги на вкладке настроек соответствуют полям конкретного типа', () => {
    for (const type of Object.values(getQuestionTypes())) {
        const { group, labels } = getQuestionFlagsByType(type)
        const draft = getQuestionDraft(extendedQuestion(type))
        const keys = Object.keys(labels)
        if (type === 'gap_fill') {
            assert.equal(group, 'grading')
            assert.deepEqual(keys, ['case_sensitive', 'trim_spaces'])
        } else if (type === 'multiple_choice' || type === 'multiple_response') {
            assert.equal(group, 'settings')
            assert.deepEqual(keys, ['shuffle_answers'])
        } else {
            assert.deepEqual(keys, [])
        }
        for (const key of keys) {
            assert.equal(typeof draft.data[group][key], 'boolean')
        }
    }
})

test('Справочники условий текста и числа совпадают с контрактом', () => {
    assert.deepEqual(getTextOperatorLabels(), {
        eq: 'Равно', contains: 'Содержит'
    })
    assert.deepEqual(getNumericOperatorLabels(), {
        eq: 'Равно', gt: 'Больше', lt: 'Меньше',
        gte: 'Больше или равно', lte: 'Меньше или равно',
        range: 'В диапазоне', tolerance: 'С допустимой погрешностью'
    })
})

test('По умолчанию форма сохраняет исходную версию каждого типа', () => {
    for (const [type] of initialAnswers) {
        const legacy = savedRecord(questionWithAnswers(type))
        for (const record of [legacy, extendedQuestion(type)]) {
            const before = structuredClone(record)
            checkQuestionResponse(record, record.id)
            const { original, draft } = getQuestionState(record)
            assert.equal(draft, null)
            assert.equal(original.data.settings.max_attempts, '1')
            assert.equal(original.data.settings.time_limit_seconds, '')
            assert.equal(original.data.hint, '')
            assert.equal(original.data.feedback.explanation, '')
            const body = getQuestionBody(original, record)
            assert.deepEqual(body.data, before.data)
            assert.deepEqual(record, before)

            const updated = savedRecord(body, record.revision + 1)
            const reopened = getQuestionDraft(updated)
            assert.equal(isQuestionChanged(original, reopened), false)
        }
    }
})

test('Каждое новое поле отдельно включает версию 2 только при записи', () => {
    const saved = newQuestion()
    const original = getQuestionDraft(saved)
    for (const [group, field, raw, expected] of [
        ['settings', 'max_attempts', ' 002 ', 2],
        ['settings', 'time_limit_seconds', '2147483647', 2147483647],
        [null, 'hint', '  Первая\nВторая  ', '  Первая\nВторая  '],
        ['feedback', 'explanation', '  \n', '  \n']
    ]) {
        const draft = structuredClone(original)
        const target = group ? draft.data[group] : draft.data
        const initial = target[field]
        target[field] = raw
        const body = getQuestionBody(draft, saved)
        const fields = group ? body.data[group] : body.data
        assert.equal(fields[field], expected)
        assert.equal(body.data.schema_version, 2)
        assert.equal(draft.data.schema_version, 1)
        assert.equal(target[field], raw)
        const response = savedRecord(body)
        checkQuestionResponse(response, response.id)
        target[field] = initial
        assert.equal(isQuestionChanged(original, draft), false)
        const reset = getQuestionBody(draft, saved)
        assert.deepEqual(reset.data, saved.data)
    }
})

test('Для попыток нужен целый лимит, время можно оставить пустым', () => {
    const saved = extendedQuestion('order')
    const draft = getQuestionDraft(saved)
    const { settings } = draft.data
    settings.max_attempts = '2147483647'
    settings.time_limit_seconds = '  '
    const body = getQuestionBody(draft, saved)
    assert.deepEqual(body.data.settings, {
        max_attempts: 2147483647, time_limit_seconds: null
    })
    for (const field of ['max_attempts', 'time_limit_seconds']) {
        const invalid = ['0', '-1', '1.1', '1e2', '2147483648', '0x10']
        if (field === 'max_attempts') {
            invalid.push('', '  ')
        }
        for (const raw of invalid) {
            settings[field] = raw
            assert.throws(() => getQuestionBody(draft, saved), {
                name: 'RangeError', field: 'data.settings.' + field
            })
            assert.equal(settings[field], raw)
        }
        settings[field] = '1'
    }
})

test('После восстановления незавершённые настройки блокируют PUT', async t => {
    const { params, calls, replies } = setupSave(t)
    const { saved, card } = params
    card.status = saved.status
    card.content = 'Правка на первой вкладке'
    card.data.settings.max_attempts = ''
    card.data.settings.time_limit_seconds = '12,'
    card.data.hint = '  Строка 1\n\nСтрока 2  '
    card.data.feedback.explanation = '  Разбор\nШаг 1\n'

    const snapshot = structuredClone(card)
    const { draft } = getQuestionState(saved, snapshot)
    assert.deepEqual(draft, card)
    const restored = { ...params, card: draft }
    await assert.rejects(saveQuestion(restored), {
        field: 'data.settings.max_attempts'
    })
    draft.data.settings.max_attempts = '3'
    await assert.rejects(saveQuestion(restored), {
        field: 'data.settings.time_limit_seconds'
    })
    assert.deepEqual(calls, [])

    draft.data.settings.time_limit_seconds = ''
    const expected = {
        ...card.data, schema_version: 2,
        settings: {
            shuffle_answers: false, max_attempts: 3, time_limit_seconds: null
        }
    }
    replies.push(Response.json({
        ...saved, revision: 8, content: card.content, data: expected
    }))
    const { record } = await saveQuestion(restored)
    assert.equal(calls.length, 1)
    const [{ method, body }] = calls
    assert.equal(method, 'PUT')
    assert.equal(body.revision, saved.revision)
    assert.equal(body.content, card.content)
    assert.deepEqual(body.data, expected)
    const reopened = getQuestionState(record)
    assert.equal(reopened.draft, null)
    assert.equal(reopened.original.data.settings.time_limit_seconds, '')
    assert.equal(reopened.original.data.hint, card.data.hint)
    assert.deepEqual(reopened.original.data.feedback, card.data.feedback)
})

test('Изменение настроек переводит все старые эталоны без потерь', () => {
    const first = newAnswerId()
    const second = newAnswerId()
    const text = [
        { id: first, text: '  Строка\nдва ' },
        { id: second, text: '' }
    ]
    const numbers = [
        { id: first, value: -999999999.999999, tolerance: 0 },
        { id: second, value: 0, tolerance: null }
    ]
    for (const [type, operator, answers] of [
        ['gap_fill', 'eq', text],
        ['numerical_fill_in_blank', 'tolerance', numbers]
    ]) {
        const saved = savedRecord(questionWithAnswers(type))
        saved.data.answers = answers
        saved.answers_count = answers.length
        const before = structuredClone(saved)
        const draft = getQuestionDraft(saved)
        draft.data.settings.max_attempts = '3'
        const body = getQuestionBody(draft, saved)
        const expected = answers.map(item => ({ ...item, operator }))
        assert.deepEqual(body.data.answers, expected)
        assert.equal(body.data.schema_version, 2)
        assert.deepEqual(saved, before)
        const updated = savedRecord(body, 2)
        checkQuestionResponse(updated, saved.id)
        const reopened = getQuestionDraft(updated)
        reopened.data.settings.max_attempts = '1'
        const reset = getQuestionBody(reopened, updated)
        assert.equal(reset.data.schema_version, 2)
        assert.deepEqual(reset.data.answers, expected)
    }
})

test('Смена на «Содержит» сохраняет UUID, текст и соседний эталон', () => {
    const type = 'gap_fill'
    const record = questionWithAnswers(type)
    const id = newAnswerId()
    const text = '  Пробелы\n±  '
    const other = { id: newAnswerId(), text: 'Да' }
    record.data.answers = [{ id, text }, other]
    const draft = getQuestionDraft(record)
    const initial = draft.data.answers
    assert.equal(getOperatorPrompt(initial[0], 'contains'), null)
    const changed = changeAnswer(type, initial, 0, 'operator', 'contains')
    draft.data.answers = moveAnswer(type, changed, 0, 1)
    const body = getQuestionBody(draft, record)
    assert.equal(body.data.schema_version, 2)
    assert.deepEqual(body.data.answers, [
        { ...other, operator: 'eq' }, { id, operator: 'contains', text }
    ])
    const saved = savedRecord(body)
    checkQuestionResponse(saved, saved.id)
    const reopened = getQuestionDraft(saved)
    assert.deepEqual(reopened.data.answers, draft.data.answers)
    const back = changeAnswer(type, changed, 0, 'operator', 'eq')
    draft.data.answers = back
    const reset = getQuestionBody(draft, record)
    assert.deepEqual(reset.data, record.data)
})

test('Числовые условия передают только операнды своего оператора', () => {
    const type = 'numerical_fill_in_blank'
    const answers = ['eq', 'gt', 'lt', 'gte', 'lte'].map(operator => {
        const id = newAnswerId()
        return { id, operator, value: -0.000001 }
    })
    answers.push(
        { id: newAnswerId(), operator: 'range', value: null, upper_bound: 0 },
        { id: newAnswerId(), operator: 'tolerance', value: 0, tolerance: null }
    )
    const saved = extendedQuestion(type, answers)
    checkQuestionResponse(saved, saved.id)
    const draft = getQuestionDraft(saved)
    const original = getQuestionBody(draft, saved)
    assert.deepEqual(original.data, saved.data)
    const range = draft.data.answers[5]
    assert.equal(range.value, '')
    assert.equal(range.upper_bound, '0')
    range.value = ' -999999999,999999 '
    range.upper_bound = '999999999,99999901'
    assert.throws(() => getQuestionBody(draft, saved), {
        name: 'RangeError', field: 'data.answers[5].upper_bound'
    })
    assert.equal(range.upper_bound, '999999999,99999901')
    for (const [raw, expected] of [
        ['', null], ['0', 0], ['-1e-6', -0.000001],
        ['999999999,999999', 999999999.999999]
    ]) {
        range.upper_bound = raw
        const body = getQuestionBody(draft, saved)
        assert.deepEqual(body.data.answers[5], {
            id: range.id, operator: 'range', value: -999999999.999999,
            upper_bound: expected
        })
    }
    assert.equal(range.value, ' -999999999,999999 ')
    assert.equal(answers[5].value, null)
})

test('Ошибки чисел указывают путь и видимую подпись поля условия', () => {
    const type = 'numerical_fill_in_blank'
    const first = { id: newAnswerId(), operator: 'eq', value: 1 }
    const id = newAnswerId()
    const range = { id, operator: 'range', value: 0, upper_bound: 1 }
    const tolerance = { id, operator: 'tolerance', value: 0, tolerance: 0 }
    for (const [condition, field, label] of [
        [range, 'value', 'От'],
        [range, 'upper_bound', 'До'],
        [tolerance, 'value', 'Значение'],
        [tolerance, 'tolerance', 'Допустимое отклонение'],
        [{ id, operator: 'gt', value: 0 }, 'value', 'Значение']
    ]) {
        const saved = extendedQuestion(type, [first, condition])
        const draft = getQuestionDraft(saved)
        draft.data.answers[1][field] = '-'
        assert.throws(() => getQuestionBody(draft, saved), {
            field: 'data.answers[1].' + field,
            message: 'Ответ 2, «' + label + '». Введите число'
        })
        assert.equal(draft.data.answers[1][field], '-')
    }
})

test('Удаление второго операнда требует подтверждения даже для нуля', () => {
    const type = 'numerical_fill_in_blank'
    const initial = addAnswer(type, [])
    const [item] = initial
    const value = ' 01,00200 '
    const input = changeAnswer(type, initial, 0, 'value', value)
    const before = structuredClone(input)
    assert.equal(getOperatorPrompt(input[0], 'tolerance'), null)
    const prompt = getOperatorPrompt(input[0], 'range')
    assert.match(prompt.message, /Допустимое отклонение/)
    const range = changeAnswer(type, input, 0, 'operator', 'range')
    assert.deepEqual(input, before)
    assert.deepEqual(range, [{
        id: item.id, operator: 'range', value, upper_bound: ''
    }])
    assert.equal(getOperatorPrompt(range[0], 'lte'), null)
    const filled = changeAnswer(type, range, 0, 'upper_bound', '-')
    const loss = getOperatorPrompt(filled[0], 'gt')
    assert.match(loss.message, /«До»/)
    const gt = changeAnswer(type, filled, 0, 'operator', 'gt')
    assert.equal(filled[0].upper_bound, '-')
    assert.deepEqual(gt, [{ id: item.id, operator: 'gt', value }])
    assert.equal(getOperatorPrompt(gt[0], 'tolerance'), null)
    const reset = changeAnswer(type, gt, 0, 'operator', 'tolerance')
    assert.deepEqual(reset, [{
        id: item.id, operator: 'tolerance', value, tolerance: ''
    }])
    const saved = questionWithAnswers(type)
    const draft = getQuestionDraft(saved)
    draft.data.answers = gt
    const body = getQuestionBody(draft, saved)
    assert.equal(body.data.schema_version, 2)
    assert.deepEqual(body.data.answers, [
        { id: item.id, operator: 'gt', value: 1.002 }
    ])
})

test('Некорректные поля версии 2 не заменяют редактируемую карточку', () => {
    const saved = extendedQuestion('multiple_choice')
    const { data } = saved
    for (const fields of [
        { schema_version: 1 }, { schema_version: 3 },
        { hint: null }, { hint: undefined },
        { feedback: { ...data.feedback, explanation: 1 } },
        { feedback: { correct: '', incorrect: '' } }
    ]) {
        const record = { ...saved, data: { ...data, ...fields } }
        assert.throws(() => checkQuestionResponse(record), /карточку/)
    }

    for (const field of ['max_attempts', 'time_limit_seconds']) {
        for (const value of [0, -1, 1.5, '2', 2147483648, undefined, null]) {
            if (value === null && field === 'time_limit_seconds') {
                continue
            }
            const settings = { ...data.settings, [field]: value }
            const record = { ...saved, data: { ...data, settings } }
            assert.throws(() => checkQuestionResponse(record), /карточку/)
        }
    }

    const legacy = savedRecord(questionWithAnswers('gap_fill'))
    legacy.data.hint = 'В старой версии этого поля нет'
    assert.throws(() => checkQuestionResponse(legacy), /карточку/)
})

test('Карточка не преобразует неизвестную версию при открытии и записи', () => {
    const saved = extendedQuestion('order')
    const draft = getQuestionDraft(saved)
    const unknown = structuredClone(saved)
    unknown.data.schema_version = 3
    assert.throws(() => getQuestionDraft(unknown), /версии 1 и 2/)
    assert.throws(() => getQuestionBody(draft, unknown), /версии 1 и 2/)
    draft.data.schema_version = 3
    assert.throws(() => getQuestionBody(draft, saved), /версии 1 и 2/)
    assert.equal(saved.data.schema_version, 2)
})

test('Форма учитывает порядок строк и игнорирует порядок полей JSON', () => {
    const type = 'gap_fill'
    const first = { id: newAnswerId(), operator: 'eq', text: 'тест' }
    const second = { id: newAnswerId(), operator: 'contains', text: 'тест' }
    const saved = extendedQuestion(type, [first, second])
    const original = getQuestionDraft(saved)
    const edited = getQuestionDraft(saved)
    edited.data.settings = { time_limit_seconds: '', max_attempts: '1' }
    assert.equal(isQuestionChanged(original, edited), false)
    edited.data.answers = moveAnswer(type, edited.data.answers, 0, 1)
    assert.equal(isQuestionChanged(original, edited), true)
    edited.data.answers = moveAnswer(type, edited.data.answers, 1, -1)
    assert.equal(isQuestionChanged(original, edited), false)
    edited.data.grading.trim_spaces = false
    assert.equal(isQuestionChanged(original, edited), true)
    assert.equal(saved.data.grading.trim_spaces, true)
})

test('Оператор и набор операндов ответа должны соответствовать версии', () => {
    const id = newAnswerId()
    const type = 'numerical_fill_in_blank'
    for (const [kind, answer] of [
        ['gap_fill', { text: '' }],
        ['gap_fill', { text: '', operator: 'gt' }],
        ['gap_fill', { text: '', operator: ['eq'] }],
        ['gap_fill', { text: '', operator: 'eq', other: 1 }],
        ['gap_fill', { text: '', operator: 'eq', tolerance: 0 }],
        ['order', { text: '', correct_order: 1, operator: 'eq' }],
        [type, { value: 1, tolerance: 0 }],
        [type, { operator: 'contains', value: 1 }],
        [type, { operator: 'eq', value: 1, text: '' }],
        [type, { operator: 'eq', value: 1, tolerance: null }],
        [type, { operator: 'lt', value: 1, upper_bound: 1 }],
        [type, { operator: 'gt', value: 1e-7 }],
        [type, { operator: 'gte', value: 1e9 }],
        [type, { operator: 'range', value: null }],
        [type, { operator: 'range', value: 2, upper_bound: 1 }],
        [type, { operator: 'range', value: 1, upper_bound: '2' }],
        [type, { operator: 'tolerance', value: 2 }],
        [type, { operator: 'tolerance', value: 2, tolerance: -1 }]
    ]) {
        const response = extendedQuestion(kind, [{ id, ...answer }])
        assert.throws(() => checkQuestionResponse(response), /карточку/)
    }
    const old = savedRecord(questionWithAnswers('gap_fill'))
    old.data.answers = [{ id, text: '', operator: 'eq' }]
    old.answers_count = 1
    assert.throws(() => checkQuestionResponse(old), /карточку/)
})

test('При смене типа настройки прохождения и тексты остаются общими', () => {
    for (const [from] of initialAnswers) {
        const record = extendedQuestion(from)
        const { data } = record
        data.hint = '  Подсказка\nна двух строках'
        data.feedback = {
            correct: 'Верно', incorrect: 'Нет', explanation: ' Пример\n! '
        }
        data.comment = 'Примечание'
        data.settings.max_attempts = 4
        data.settings.time_limit_seconds = 17
        const draft = getQuestionDraft(record)
        const before = structuredClone(draft)
        for (const [to] of initialAnswers) {
            const change = getTypeChange(draft, to)
            assert.equal(change.loss, null)
            const body = getQuestionBody(change.card, record)
            const { settings, grading } = getQuestionOptionsByType(to)
            assert.deepEqual(body.data, {
                ...data, grading,
                settings: { ...settings, max_attempts: 4, time_limit_seconds: 17 }
            })
            const saved = savedRecord(body)
            checkQuestionResponse(saved, record.id)
            const reopened = getQuestionDraft(saved)
            assert.equal(isQuestionChanged(change.card, reopened), false)
        }
        assert.deepEqual(draft, before)
    }
})

test('Восстановление черновика сохраняет сырой ввод и исходную запись', () => {
    const type = 'numerical_fill_in_blank'
    for (const saved of [questionWithAnswers(type), extendedQuestion(type)]) {
        const state = getQuestionState(saved)
        const draft = structuredClone(state.original)
        const id = newAnswerId()
        draft.data.answers = [
            { id, operator: 'range', value: '-0,000001', upper_bound: '-' }
        ]
        draft.data.settings.max_attempts = '003'
        draft.data.settings.time_limit_seconds = '12'
        draft.data.hint = 'а\nб'
        draft.data.feedback.explanation = '  в  '
        const snapshot = structuredClone({ saved, draft })
        const restored = getQuestionState(snapshot.saved, snapshot.draft)
        assert.deepEqual(restored.saved, saved)
        assert.deepEqual(restored.original, state.original)
        assert.deepEqual(restored.draft, draft)
        const change = getTypeChange(restored.draft, 'gap_fill')
        assert.equal(change.loss, 'answers')
        assert.deepEqual(restored.draft, draft)
        assert.equal(change.card.data.hint, draft.data.hint)
        assert.deepEqual(change.card.data.feedback, draft.data.feedback)
        restored.draft.data.answers[0].upper_bound = '0'
        const body = getQuestionBody(restored.draft, restored.saved)
        assert.equal(body.revision, saved.revision)
        assert.deepEqual(body.data.answers, [
            { id, operator: 'range', value: -0.000001, upper_bound: 0 }
        ])
        const reset = getQuestionState(saved, restored.original)
        assert.equal(reset.draft, null)
    }
})

const items = [
    { id: newAnswerId(), text: '  Казань\n**город** ' },
    { id: newAnswerId(), text: '<b>Москва</b>' }
]
const choices = items.map((item, i) => ({ ...item, is_correct: i === 1 }))
const unchecked = items.map(item => ({ ...item, is_correct: false }))
const ranked = items.map((item, i) => ({ ...item, correct_order: i + 1 }))
const shuffled = { shuffle_answers: true }
const conversionSources = {
    multiple_choice: { answers: choices, settings: shuffled },
    multiple_response: {
        answers: items.map(item => ({ ...item, is_correct: true })),
        settings: { ...shuffled, max_choices: '2' }
    },
    gap_fill: {
        answers: items, grading: { case_sensitive: true, trim_spaces: false }
    },
    numerical_fill_in_blank: {
        answers: [{ id: newAnswerId(), value: '-', tolerance: '0,05' }]
    },
    match_item: {
        answers: [{ id: newAnswerId(), left: items[0], right: items[1] }]
    },
    order: { answers: ranked }
}

function conversionDraft(type, specifics = {}) {
    const record = questionWithAnswers(type)
    const draft = getQuestionDraft(record)
    const overrides = structuredClone(specifics)
    const settings = { ...draft.data.settings, ...overrides.settings }
    const feedback = { correct: 'Да\n!', incorrect: '  Нет  ', explanation: '' }
    return {
        ...draft, title: 'Города', code: '001', status: 'active',
        default_points: '1,50', content: 'Текст\nвопроса',
        data: {
            ...draft.data, ...overrides, settings, feedback,
            comment: '<b>Для автора</b>'
        }
    }
}

// Остальные 24 направления очищают несовместимые ответы и настройки.
const compatible = {
    multiple_choice: {
        multiple_response: [null, choices, { ...shuffled, max_choices: null }],
        order: ['marks', ranked, {}]
    },
    multiple_response: {
        multiple_choice: ['marks', unchecked, shuffled],
        order: ['marks', ranked, {}]
    },
    order: {
        multiple_choice: ['order', unchecked, { shuffle_answers: false }],
        multiple_response: [
            'order', unchecked, { shuffle_answers: false, max_choices: null }
        ]
    }
}

for (const [from, source] of Object.entries(conversionSources)) {
    for (const to of Object.keys(conversionSources)) {
        if (from === to) {
            continue
        }
        test('Смена типа ' + from + ' → ' + to, () => {
            const draft = conversionDraft(from, source)
            const before = structuredClone(draft)
            const change = getTypeChange(draft, to)
            const options = getQuestionOptionsByType(to)
            const rule = compatible[from]?.[to]
            const [loss, answers, settings] = rule ?? [
                'answers', [], options.settings
            ]
            const expected = conversionDraft(to, { answers, settings })
            assert.equal(change.loss, loss)
            assert.deepEqual(change.card, expected)

            const saved = { id: 'a', revision: 7 }
            const body = getQuestionBody(change.card, saved)
            const put = JSON.parse(JSON.stringify(body))
            const data = {
                schema_version: 1, answers, settings, grading: options.grading,
                feedback: { correct: 'Да\n!', incorrect: '  Нет  ' },
                comment: '<b>Для автора</b>'
            }
            assert.deepEqual(put, {
                ...expected, data, default_points: 1.5, revision: 7
            })
            const record = savedRecord(put, 8)
            checkQuestionResponse(record, saved.id)
            assert.deepEqual(getQuestionDraft(record), {
                ...expected, default_points: '1.5'
            })
            // При отмене достаточно отбросить результат преобразования.
            assert.deepEqual(draft, before)

            const empty = conversionDraft(from)
            const direct = getTypeChange(empty, to)
            assert.equal(direct.loss, null)
            assert.equal(getTypeWarningByLoss(direct), '')
            assert.deepEqual(direct.card, conversionDraft(to))
        })
    }
}

test('Предупреждение описывает только фактические потери', () => {
    const single = conversionDraft('multiple_choice', { answers: choices })
    const reset = getTypeChange(single, 'gap_fill')
    assert.match(getTypeWarningByLoss(reset), /варианты ответов и связанные/)
    const order = getTypeChange(single, 'order')
    assert.match(getTypeWarningByLoss(order), /Отметки правильных ответов/)
    const back = getTypeChange(order.card, 'multiple_choice')
    assert.match(getTypeWarningByLoss(back), /Порядок вариантов/)
    const multi = getTypeChange(single, 'multiple_response')
    multi.card.data.settings.max_choices = '1'
    const limited = getTypeChange(multi.card, 'multiple_choice')
    const message = getTypeWarningByLoss(limited)
    assert.match(message, /Тексты вариантов ответов сохранятся/)
    assert.doesNotMatch(message, /Отметки/)
    multi.card.data.answers = []
    const empty = getTypeChange(multi.card, 'gap_fill')
    const settings = getTypeWarningByLoss(empty)
    assert.match(settings, /Настройки/)
    assert.doesNotMatch(settings, /вариант/)
})

test('Одна отметка и перемешивание сохраняются в обоих направлениях', () => {
    const single = conversionDraft('multiple_choice', {
        answers: choices, settings: shuffled
    })
    const multi = getTypeChange(single, 'multiple_response')
    const back = getTypeChange(multi.card, 'multiple_choice')
    assert.equal(back.loss, null)
    assert.deepEqual(back.card, single)
    multi.card.data.settings.max_choices = '1'
    const limited = getTypeChange(multi.card, 'multiple_choice')
    assert.equal(limited.loss, 'settings')
    assert.deepEqual(limited.card, single)
    assert.equal(multi.card.data.settings.max_choices, '1')
})

test('Переход к множественному выбору сохраняет все отметки черновика', () => {
    const { answers } = conversionSources.multiple_response
    const draft = conversionDraft('multiple_choice', { answers })
    draft.status = 'draft'
    const change = getTypeChange(draft, 'multiple_response')
    assert.equal(change.loss, null)
    assert.deepEqual(change.card.data.answers, answers)
})

test('Предупреждение зависит от удаляемых настроек даже без вариантов', () => {
    for (const [from, key, value, to] of [
        ['multiple_choice', 'shuffle_answers', true, 'order'],
        ['multiple_response', 'shuffle_answers', true, 'gap_fill'],
        ['multiple_response', 'max_choices', '2', 'multiple_choice'],
        ['multiple_response', 'max_choices', '0', 'order'],
        ['multiple_response', 'max_choices', '1', 'match_item'],
        ['gap_fill', 'case_sensitive', true, 'multiple_choice'],
        ['gap_fill', 'trim_spaces', false, 'numerical_fill_in_blank']
    ]) {
        const draft = conversionDraft(from)
        const options = from === 'gap_fill' ? 'grading' : 'settings'
        draft.data[options][key] = value
        const change = getTypeChange(draft, to)
        assert.equal(change.loss, 'settings', key)
        assert.deepEqual(change.card, conversionDraft(to))
        assert.equal(draft.data[options][key], value)
    }
})

test('Без отметок и особых настроек выбор можно сразу ранжировать', () => {
    for (const type of ['multiple_choice', 'multiple_response']) {
        const draft = conversionDraft(type, { answers: unchecked })
        if (type === 'multiple_response') {
            draft.data.settings.max_choices = '  '
        }
        const change = getTypeChange(draft, 'order')
        assert.equal(change.loss, null)
        assert.deepEqual(change.card.data.answers, ranked)
    }
})

test('Смена типа защищает от удаления даже пустой ответ с UUID', () => {
    const draft = conversionDraft('match_item')
    draft.data.answers = addAnswer(draft.type, [])
    const same = getTypeChange(draft, draft.type)
    assert.equal(same.loss, null)
    assert.equal(same.card, draft)
    assert.equal(getTypeChange(draft, 'gap_fill').loss, 'answers')
})

test('max_choices допускает пустое значение или положительное целое', () => {
    const record = questionWithAnswers('multiple_response')
    record.data.settings.shuffle_answers = true
    record.data.settings.max_choices = 3
    const draft = getQuestionDraft(record)
    const original = getQuestionBody(draft, record)
    assert.deepEqual(original.data, record.data)
    for (const [raw, expected] of [['', null], ['  ', null], ['02', 2]]) {
        draft.data.settings.max_choices = raw
        const body = getQuestionBody(draft, record)
        assert.deepEqual(body.data.settings, {
            max_choices: expected, shuffle_answers: true
        })
    }
    for (const raw of ['0', '-1', '1.1', '1e2', '9007199254740993']) {
        draft.data.settings.max_choices = raw
        assert.throws(() => getQuestionBody(draft, record), {
            name: 'RangeError', field: 'data.settings.max_choices'
        })
    }
    assert.equal(record.data.settings.max_choices, 3)
})

test('Числовые строки проверяются только при подготовке тела запроса', () => {
    const type = 'numerical_fill_in_blank'
    const record = questionWithAnswers(type)
    record.data.answers = [
        { id: newAnswerId(), value: null, tolerance: 0 },
        { id: newAnswerId(), value: -999999999.999999, tolerance: null }
    ]
    const draft = getQuestionDraft(record)
    const [a, b] = draft.data.answers
    assert.deepEqual([a.value, a.tolerance], ['', '0'])
    assert.deepEqual([b.value, b.tolerance], ['-999999999.999999', ''])
    const original = getQuestionBody(draft, record)
    assert.deepEqual(original.data, record.data)
    b.value = '-'
    assert.throws(() => getQuestionBody(draft, record), {
        name: 'RangeError', field: 'data.answers[1].value'
    })
    assert.equal(b.value, '-')
    b.value = '0'
    b.tolerance = '-0,1'
    assert.throws(() => getQuestionBody(draft, record), {
        name: 'RangeError', field: 'data.answers[1].tolerance'
    })
    b.tolerance = '999999999,999999'
    const edited = getQuestionBody(draft, record)
    assert.deepEqual(edited.data.answers[1], {
        id: b.id, value: 0, tolerance: 999999999.999999
    })
    assert.equal(record.data.answers[1].value, -999999999.999999)
    assert.equal(b.tolerance, '999999999,999999')
})

test('Числовой эталон сохраняет точную десятичную запись в JSON', () => {
    const cases = [
        ['', 'null'],
        ['   ', 'null'],
        ['0', '0'],
        ['-0,000000', '0'],
        ['  0000,500000  ', '0.5'],
        ['0.000001', '0.000001'],
        ['-0.123456', '-0.123456'],
        ['999999999,999999', '999999999.999999'],
        ['-999999999.999999', '-999999999.999999'],
        ['1.2345678e1', '12.345678'],
        ['999999999999999E-6', '999999999.999999'],
        ['-1e-6', '-0.000001']
    ]
    for (const [source, expected] of cases) {
        const number = parseAnswerNumber(source, 'value')
        const serialized = JSON.stringify(number)
        assert.equal(serialized, expected, source)
        if (!expected.startsWith('-')) {
            const tolerance = parseAnswerNumber(source, 'tolerance')
            assert.equal(tolerance, number, source)
        }
    }
})

test('Ошибки числа обнаруживаются до округления исходной строки', () => {
    const invalid = [
        '-1000000000', '1000000000', '-999999999.9999991',
        '999999999.99999901', '0.0000001', '0.5000000', '1e-7', '1e9',
        '1e9999999999', '1e-9999999999', '1.2.3', '1,2.3', '0x10', '1 2',
        'NaN', 'Infinity', '.', '-', ',', '1e', 'e1'
    ]
    for (const source of invalid) {
        assert.throws(() => parseAnswerNumber(source), RangeError, source)
    }
    const negative = () => parseAnswerNumber('-0,000001', 'tolerance')
    assert.throws(negative, /Допуск/)
})

function testApiError(status, data, message, path = 'questions') {
    const raw = typeof data === 'string'
    const details = raw ? null : data
    const label = details?.error ?? message
    test(`structureApi читает HTTP ${status} один раз (${label})`, async t => {
        const body = raw ? data : JSON.stringify(details)
        const response = new Response(body, { status })
        const json = t.mock.method(response, 'json')
        t.mock.method(globalThis, 'fetch', async () => response)

        const request = structureApi(path)
        await assert.rejects(request, {
            status,
            code: details?.error,
            message,
            field: details?.field,
            details
        })
        const reads = json.mock.callCount()
        assert.equal(reads, 1)
    })
}

for (const [error, field, message] of [
    [
        'question_validation_failed',
        'data.answers[2].text',
        'Заполните текст ответа'
    ],
    ['question_invalid_type', 'type', 'Неизвестный тип вопроса'],
    ['question_invalid_status', 'status', 'Неизвестный статус вопроса'],
    [
        'question_unsupported_schema_version',
        'data.schema_version',
        'Поддерживаются только версии 1 и 2 документа вопроса'
    ]
]) {
    testApiError(400, { error, message, field }, message)
}

const notFound = {
    error: 'question_not_found',
    field: 'id',
    message: 'Вопрос не найден'
}
testApiError(404, notFound, notFound.message)
testApiError(409, { error: 'question_revision_conflict' },
    'Вопрос был изменён другим пользователем.')
testApiError(409, {
    error: 'question_status_confirmation_required',
    tests_count: 7
}, 'Подтвердите изменение статуса вопроса.')

const unavailable = 'Сервис временно недоступен.'
const tooLarge = 'Размер запроса превышает допустимый предел.'
testApiError(401, { error: 'Unauthorized' }, 'Сессия завершена.')
testApiError(403, { error: 'Forbidden' }, 'Доступ запрещён.')
testApiError(413, { error: 'Request Entity Too Large' }, tooLarge)
testApiError(500, { error: 'Internal Server Error' }, unavailable)
testApiError(400, { message: '  ' }, 'Проверьте поля.')
testApiError(404, { message: {} }, 'Объект не найден.')
testApiError(401, '', 'Сессия завершена.')
testApiError(413, '<html>413</html>', tooLarge)
testApiError(503, '{', unavailable)

for (const [label, body] of [['пустой', ''], ['повреждённый', '{"id":']]) {
    test(`structureApi отклоняет ${label} ответ HTTP 200`, async t => {
        const response = new Response(body)
        t.mock.method(globalThis, 'fetch', async () => response)
        const request = structureApi('questions')
        await assert.rejects(request, {
            message: 'Не удалось прочитать ответ сервера.'
        })
    })
}

testApiError(409, { error: 'position_not_active' },
    'Назначить сотрудника можно только на действующую должность.', 'positions')
testApiError(409, { error: 'position_org_change' },
    'Выберите подразделение текущей организации должности.', 'positions')

const conflict =
    'Конфликт версии или недопустимая кадровая операция. Обновите данные.'
for (const [path, error] of [
    ['subdivisions/id/transfer', 'transfer_changed'],
    ['accounts', 'account_login_taken'],
    ['accounts/id', 'last_active_admin'],
    ['accounts/id/password', 'account_changed'],
    ['collaborators/id/password', 'portal_login_required']
]) {
    testApiError(409, { error }, conflict, path)
}

test('structureApi сохраняет формат PUT и снимает таймаут', async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] })
    const body = { name: 'Инженер' }
    const saved = { ...body, id: 'id' }
    const response = Response.json(saved)
    const fetch = t.mock.method(globalThis, 'fetch', async () => response)
    const result = await structureApi('positions/id', 'PUT', body)
    assert.deepEqual(result, saved)
    const [url, options] = fetch.mock.calls[0].arguments
    assert.equal(url, '/api/admin/positions/id')
    assert.equal(options.method, 'PUT')
    assert.equal(options.headers['Content-Type'], 'application/json')
    const sent = JSON.parse(options.body)
    assert.deepEqual(sent, body)
    t.mock.timers.tick(10000)
    assert.equal(options.signal.aborted, false)
})

test('Таймаут structureApi работает и с внешним сигналом', async t => {
    t.mock.timers.enable({ apis: ['setTimeout'] })
    const controller = new AbortController()
    const fetch = t.mock.method(globalThis, 'fetch', (_, { signal }) => {
        return new Promise((resolve, reject) => {
            signal.addEventListener('abort', () => reject(signal.reason))
        })
    })
    const request = structureApi('questions', 'GET', undefined, controller.signal)
    t.mock.timers.tick(9999)
    const [, options] = fetch.mock.calls[0].arguments
    assert.equal(options.signal.aborted, false)
    t.mock.timers.tick(1)
    await assert.rejects(request, { name: 'AbortError' })
    assert.equal(controller.signal.aborted, false)
})

test('Отмена во время чтения ошибки не превращается в конфликт', async t => {
    const controller = new AbortController()
    t.mock.method(globalThis, 'fetch', async (_, { signal }) => ({
        ok: false,
        status: 409,
        async json() {
            controller.abort()
            signal.throwIfAborted()
        }
    }))
    const request = structureApi('questions', 'GET', undefined, controller.signal)
    await assert.rejects(request, { name: 'AbortError' })
})
