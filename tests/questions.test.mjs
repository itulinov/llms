import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAnswerNumber } from '../admin/src/Questions/answers.js'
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
