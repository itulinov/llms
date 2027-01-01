import { structureApi } from '../structure-api.js'
import { parseTestJSON } from '../Tests/numbers.js'
import { getResultPageSize, positiveInt64, resultUUID } from './helpers.js'
import { checkResultEvents, checkResultQuestions } from './protocolResponse.js'
import {
    checkInvalidatedResult,
    checkInvalidationConfirmation,
    checkResultAttempt,
    checkResultAttempts,
    checkResultResponse
} from './resultResponse.js'

function resultPath(id) {
    return 'test-results/' + resultUUID(id)
}

function attemptPath(saved, attemptId) {
    return resultPath(saved.id) + '/attempts/' + resultUUID(attemptId)
}

function protocolPath({ saved, attempt }) {
    if (attempt.assignment_id !== saved.id) {
        throw new Error('Попытка не принадлежит результату.')
    }
    return attemptPath(saved, attempt.id) + '/questions'
}

async function read(path, signal) {
    signal.throwIfAborted()
    const options = { parse: parseTestJSON }
    const record = await structureApi(path, 'GET', undefined, signal, options)
    signal.throwIfAborted()
    return record
}

export async function readResult(id, signal, minimum = 1n) {
    const path = resultPath(id)
    const record = await read(path, signal)
    const expected = id.toLowerCase()
    checkResultResponse(record, expected, minimum)
    return record
}

async function readPage(path, params, signal, check) {
    const { limit = getResultPageSize(), offset = 0, sectionId } = params
    const large = typeof offset === 'bigint' && offset <= 9223372036854775807n
    const exact = large || Number.isSafeInteger(offset)
    if (!Number.isInteger(limit) || limit < 1 || limit > 100 ||
        !exact || offset < 0) {
        throw new Error('Некорректные параметры страницы результата.')
    }
    const search = new URLSearchParams({ limit, offset })
    if (sectionId) {
        search.set('section_id', sectionId)
    }
    const page = await read(path + '?' + search, signal)
    check(page, { ...params, offset, limit })
    return page
}

export async function readResultAttempts(params, signal) {
    const path = resultPath(params.saved.id) + '/attempts'
    return readPage(path, params, signal, checkResultAttempts)
}

export async function readResultAttempt(params, signal) {
    const { saved, attemptId } = params
    const id = resultUUID(attemptId)
    const path = attemptPath(saved, id)
    const detail = await read(path, signal)
    checkResultAttempt(detail, { ...params, attemptId: id })
    return detail
}

export async function readResultQuestions(params, signal) {
    const path = protocolPath(params)
    const filter = params.sectionId
    const sectionId = filter == null ? null : resultUUID(filter)
    const { sections } = params.attempt
    if (sectionId && sections.length &&
        !sections.some(row => resultUUID(row.section_id) === sectionId)) {
        throw new Error('Раздел не принадлежит попытке.')
    }
    return readPage(path, { ...params, sectionId }, signal, checkResultQuestions)
}

export async function readResultEvents(params, signal) {
    const { question, attempt, limit, offset } = params
    if (question.attempt_id !== attempt.id) {
        throw new Error('Вопрос не принадлежит попытке.')
    }
    const path = protocolPath(params) + '/' + resultUUID(question.item_id)
    const query = { question, attempt, limit, offset, sequence: params.sequence }
    return readPage(path + '/events', query, signal, checkResultEvents)
}

async function confirmInvalidation(request, signal, onPending) {
    const { id, body, key } = request
    const path = resultPath(id) + '/invalidate'
    const options = { headers: { 'Idempotency-Key': key }, parse: parseTestJSON }
    onPending(request)
    try {
        const reply = await structureApi(path, 'POST', body, signal, options)
        signal.throwIfAborted()
        checkInvalidationConfirmation(reply, request)
        const accepted = { ...request, confirmation: reply }
        onPending(accepted)
        return accepted
    } catch (problem) {
        signal.throwIfAborted()
        // При обрыве или смене сессии исход подтверждения пока неизвестен.
        if ([400, 404, 409, 413].includes(problem.status)) {
            onPending(null)
        }
        throw problem
    }
}

export async function writeInvalidation({ saved, request, onPending }, signal) {
    signal.throwIfAborted()
    const revision = positiveInt64(saved.revision)
    if (saved.id !== request.id || !revision ||
        revision !== positiveInt64(request.body.revision)) {
        throw new Error('Запрос не соответствует редакции результата.')
    }
    if (request.confirmation) {
        checkInvalidationConfirmation(request.confirmation, request)
    }
    const accepted = request.confirmation
        ? request
        : await confirmInvalidation(request, signal, onPending)
    const { confirmation } = accepted
    const minimum = positiveInt64(confirmation.revision)
    const record = await readResult(saved.id, signal, minimum)
    signal.throwIfAborted()
    checkInvalidatedResult(record, saved, accepted)
    return record
}
