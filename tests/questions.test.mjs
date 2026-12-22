import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAnswerNumber } from '../admin/src/Questions/answers.js'
import { structureApi } from '../admin/src/structure-api.js'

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
