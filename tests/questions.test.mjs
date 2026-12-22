import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
    addAnswer,
    changeAnswer,
    moveAnswer,
    newAnswerId,
    parseAnswerNumber,
    removeAnswer
} from '../admin/src/Questions/answers.js'
import {
    canChangeQuestionType,
    checkQuestionResponse,
    getQuestionBody,
    getQuestionDraft,
    getQuestionOptionsByType,
    isQuestionChanged,
    newQuestion
} from '../admin/src/Questions/helpers.js'
import { structureApi } from '../admin/src/structure-api.js'

test('Новый вопрос получает собственный пустой документ версии 1', () => {
    const record = newQuestion()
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
    assert.deepEqual(newQuestion(), expected)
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
    assert.deepEqual(post, {
        ...initial, code: null, content: null, title: draft.title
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
    const record = { ...newQuestion(), id: 'a', revision: 1 }
    checkQuestionResponse(record, 'a')
    for (const changes of [
        { id: 'b' }, { revision: 0 }, { data: null }, { title: null },
        { type: 'unknown' }, { status: 'unknown' }, { default_points: '2' },
        { data: { ...record.data, schema_version: 2 } },
        { data: { ...record.data, answers: {} } }
    ]) {
        const response = { ...record, ...changes }
        assert.throws(() => checkQuestionResponse(response, 'a'), /карточку/)
    }
})

test('Нельзя открыть повреждённые ответы как пустые поля', () => {
    const id = newAnswerId()
    for (const [type, answer] of [
        ['multiple_choice', { id, text: '', is_correct: 'false' }],
        ['gap_fill', null],
        ['numerical_fill_in_blank', { id, value: '1', tolerance: 0 }],
        ['match_item', { id, left: { id: newAnswerId(), text: 'Москва' } }],
        ['order', { id, text: {} }]
    ]) {
        const record = { ...questionWithAnswers(type), id: 'a', revision: 1 }
        record.data.answers = [answer]
        assert.throws(() => checkQuestionResponse(record, 'a'), /карточку/)
    }
})

test('Изменение общих полей оставляет ответы и настройки неизменными', () => {
    const record = newQuestion()
    const { data } = record
    assert.equal(canChangeQuestionType(data), true)
    data.settings.shuffle_answers = true
    assert.equal(canChangeQuestionType(data), false)
    data.settings.shuffle_answers = false
    data.answers.push({
        id: '06c2fdf4-50e1-4b9e-852d-372355b38308',
        text: 'Москва', is_correct: true
    })
    assert.equal(canChangeQuestionType(data), false)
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
    ['gap_fill', { text: '' }],
    ['numerical_fill_in_blank', { value: '', tolerance: '0' }],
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
        'Поддерживается только версия 1 документа вопроса'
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
