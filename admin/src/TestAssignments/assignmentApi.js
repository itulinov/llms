import { newAnswerId as newUUID } from '../Questions/answers.js'
import { structureApi } from '../structure-api.js'
import { isTestUUID } from '../Tests/testResponse.js'
import {
    checkAssignmentResponse,
    checkAssignmentWrite,
    checkConfirmation
} from './assignmentResponse.js'
import { getAssignmentActions, getBodyByAction } from './helpers.js'

function assignmentPath(id) {
    if (!isTestUUID(id)) {
        throw new Error('Некорректный идентификатор назначения.')
    }
    return 'test-assignments/' + id
}

export async function readAssignment(id, signal, minimum = 1) {
    signal.throwIfAborted()
    const path = assignmentPath(id)
    const record = await structureApi(path, 'GET', undefined, signal)
    signal.throwIfAborted()
    checkAssignmentResponse(record, id, minimum)
    return record
}

function getRouteByAction(action, id) {
    const actions = getAssignmentActions()
    if (action === actions.create) {
        return { path: 'test-assignments', method: 'POST' }
    }

    const path = assignmentPath(id)
    if (action === actions.update) {
        return { path, method: 'PUT' }
    }

    return { path: path + '/' + action, method: 'POST' }
}

export function getAssignmentRequest(action, state, input) {
    const body = getBodyByAction(action, state, input)
    const { saved, pending } = state
    if (pending) {
        const before = JSON.stringify(pending.body)
        if (pending.action !== action || before !== JSON.stringify(body)) {
            throw new Error('Повторите исходный запрос назначения.')
        }
        return pending
    }

    const id = saved.id
    const route = getRouteByAction(action, id)
    const key = newUUID()
    return { action, id, ...route, body, key }
}

async function confirmAssignment(request, signal, onPending) {
    const { path, method, body, key } = request
    const headers = { 'Idempotency-Key': key }
    onPending(request)
    try {
        const result = await structureApi(path, method, body, signal, { headers })
        signal.throwIfAborted()
        checkConfirmation(result, request)
        const accepted = { ...request, confirmation: result }
        onPending(accepted)
        return accepted
    } catch (problem) {
        signal.throwIfAborted()
        // Обрыв, ошибка чтения и истечение сессии оставляют исходный запрос
        // для явного повтора. Отказ сервера позволяет исправить параметры.
        if ([400, 404, 409, 413].includes(problem.status)) {
            onPending(null)
        }
        throw problem
    }
}

// При потере ответа на GET уже есть подтверждение. Повторяем только чтение.
export async function writeAssignment(params, signal) {
    signal.throwIfAborted()
    const { saved, request, onPending } = params
    const accepted = request.confirmation
        ? request
        : await confirmAssignment(request, signal, onPending)
    const { assignment_id, revision } = accepted.confirmation
    const record = await readAssignment(assignment_id, signal, revision)
    signal.throwIfAborted()
    checkAssignmentWrite(record, saved, accepted)
    return { record, confirmation: accepted.confirmation }
}
