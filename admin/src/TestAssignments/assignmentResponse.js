import { isTestInteger } from '../Tests/numbers.js'
import { isTestUUID } from '../Tests/testResponse.js'
import { isAssignmentTime, isEarlier } from './dates.js'
import { getAssignmentActions, getAssignmentStatuses } from './helpers.js'

function isRevision(value) {
    return Number.isSafeInteger(value) && value > 0
}

function hasProgress(record) {
    const { attempts_started, attempts_remaining, attempts_limit } = record
    return Number.isSafeInteger(attempts_started) && attempts_started >= 0 &&
        Number.isSafeInteger(attempts_remaining) && attempts_remaining >= 0 &&
        Number.isSafeInteger(attempts_limit) && attempts_limit >= 0 &&
        typeof record.availability === 'string' &&
        typeof record.can_start === 'boolean' &&
        typeof record.can_continue === 'boolean' &&
        typeof record.can_start_next_attempt === 'boolean'
}

function hasDates(record) {
    const required = ['created_at', 'updated_at', 'assigned_at', 'server_time']
    const optional = [
        'available_from', 'due_at', 'effective_due_at', 'started_at',
        'last_activity_at', 'next_attempt_at', 'expires_at', 'finished_at'
    ]
    return required.every(field => isAssignmentTime(record[field])) &&
        optional.every(field => record[field] === null ||
            isAssignmentTime(record[field]))
}

function hasAssignmentFields(record) {
    const statuses = getAssignmentStatuses()
    const values = Object.values(statuses)
    const links = [
        'creation_operation_id', 'previous_assignment_id', 'assigned_by'
    ]
    return isTestUUID(record.collaborator_id) && isTestUUID(record.test_id) &&
        isTestUUID(record.test_version_id) && isTestInteger(record.version) &&
        links.every(key => record[key] === null || isTestUUID(record[key])) &&
        typeof record.collaborator_fullname === 'string' &&
        typeof record.test_name === 'string' && values.includes(record.status) &&
        typeof record.creation_method === 'string' &&
        typeof record.source_type === 'string' &&
        (record.assigned_by_login === null ||
            typeof record.assigned_by_login === 'string') &&
        (record.time_limit_seconds === null ||
            isTestInteger(record.time_limit_seconds))
}

export function checkAssignmentResponse(record, id, minimum = 1) {
    if (record?.id !== id || !isRevision(record.revision) ||
        !hasAssignmentFields(record) || !hasDates(record) ||
        !hasProgress(record)) {
        throw new Error('Не удалось прочитать карточку назначения.')
    }
    if (record.revision < minimum) {
        throw new Error('Получена устаревшая редакция назначения.')
    }
}

export function checkConfirmation(result, request) {
    const actions = getAssignmentActions()
    const { action, id, body } = request
    const creates = action === actions.create || action === actions.reassign
    const valid = isTestUUID(result?.operation_id) &&
        isTestUUID(result.assignment_id) && isRevision(result.revision)
    const matches = valid && (creates
        ? result.assignment_id !== id
        : result.assignment_id === id && result.revision > body.revision)
    if (!matches) {
        throw new Error('Не удалось подтвердить операцию назначения.')
    }
}

function sameTime(actual, expected) {
    if (actual === null || expected === null) {
        return actual === expected
    }
    return !isEarlier(actual, expected) && !isEarlier(expected, actual)
}

function matchesChange(record, request) {
    const actions = getAssignmentActions()
    const statuses = getAssignmentStatuses()
    const { action, body, confirmation } = request
    if (action === actions.cancel) {
        return record.status === statuses.cancelled
    }

    // Повтор из журнала может вернуть подтверждение более ранней редакции.
    if (record.revision > confirmation.revision) {
        return true
    }

    if (!sameTime(record.due_at, body.due_at)) {
        return false
    }

    if (action === actions.extend) {
        return record.status === statuses.inProgress
    }

    return record.status === statuses.assigned &&
        sameTime(record.available_from, body.available_from) &&
        record.time_limit_seconds === body.time_limit_seconds
}

export function checkAssignmentWrite(record, saved, request) {
    const { body, confirmation } = request
    const creates = record.id !== saved.id
    const matches = record.test_id === (body.test_id ?? saved.test_id) &&
        record.collaborator_id === (body.collaborator_id ?? saved.collaborator_id)
    const publication = body.test_version_id ?? saved.test_version_id
    const source = !creates ||
        record.creation_operation_id === confirmation.operation_id &&
        record.previous_assignment_id === (saved.id ?? null)
    if (!matches || !source || record.test_version_id !== publication ||
        creates && record.version > body.expected_published_version ||
        !matchesChange(record, request)) {
        throw new Error('Карточка не соответствует подтверждённой операции.')
    }
}
