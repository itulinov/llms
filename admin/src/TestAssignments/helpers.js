import { isTestInteger, parseTestInteger } from '../Tests/numbers.js'
import { isTestUUID } from '../Tests/testResponse.js'
import {
    formatAssignmentDate,
    isEarlier,
    parseAssignmentDate
} from './dates.js'

export function getAssignmentStatuses() {
    return {
        assigned: 'assigned',
        inProgress: 'in_progress',
        completed: 'completed',
        expired: 'expired',
        cancelled: 'cancelled'
    }
}

export function getAssignmentColumns(collaboratorId) {
    const employee = ['collaborator_fullname', 'Сотрудник']
    const test = ['test_name', 'Тест']
    const links = collaboratorId ? [test, employee] : [employee, test]
    return [
        ...links,
        ['version', 'Версия'],
        ['status', 'Статус'],
        ['available_from', 'Доступен с'],
        ['due_at', 'Срок окончания'],
        ['attempts_started', 'Попытки'],
        ['source_type', 'Источник'],
        ['assigned_at', 'Дата назначения']
    ]
}

export function getAssignmentActions() {
    return {
        create: 'create',
        update: 'update',
        extend: 'extend',
        cancel: 'cancel',
        reassign: 'reassign'
    }
}

export function getAvailableActions(saved) {
    if (!saved) {
        return {}
    }
    if (!saved.id) {
        return { create: true }
    }

    const statuses = getAssignmentStatuses()
    const { status, due_at, effective_due_at, server_time } = saved
    if (status === statuses.assigned) {
        return { update: true, cancel: true }
    }

    if (status === statuses.inProgress) {
        const extend = Boolean(due_at && effective_due_at) &&
            isEarlier(server_time, effective_due_at)
        return { extend, cancel: true }
    }

    return { reassign: true }
}

export function getAssignmentTest(option) {
    return {
        test_id: option?.test_id ?? null,
        test_name: option?.name ?? '',
        test_version_id: option?.test_version_id ?? null,
        version: option?.published_version ?? null,
        expected_published_version: option?.published_version ?? null,
        published_at: option?.published_at ?? null,
        published_by_login: option?.published_by_login ?? ''
    }
}

export function newAssignment(initialAssignment) {
    const test = getAssignmentTest(null)
    return {
        ...test,
        collaborator_id: null,
        collaborator_fullname: '',
        ...initialAssignment,
        available_from: null,
        due_at: null,
        time_limit_seconds: null
    }
}

export function getAssignmentState(saved, draft = null) {
    const available_from = formatAssignmentDate(saved.available_from)
    const due_at = formatAssignmentDate(saved.due_at)
    const time_limit_seconds = String(saved.time_limit_seconds ?? '')
    const original = { ...saved, available_from, due_at, time_limit_seconds }
    return { saved, original, draft }
}

export function changeAssignment(state, changes) {
    const { saved, original, draft, pending } = state
    const allowed = getAvailableActions(saved)
    if (pending || !allowed.create && !allowed.update) {
        return state
    }
    const fields = allowed.create
        ? Object.keys(original)
        : ['available_from', 'due_at', 'time_limit_seconds']
    const current = draft ?? original
    const next = { ...current }
    for (const field of fields) {
        if (Object.hasOwn(changes, field)) {
            next[field] = changes[field]
        }
    }
    const changed = fields.some(field => next[field] !== original[field])
    return { ...state, draft: changed ? next : null }
}

function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

export function getAssignmentPeriod(card, saved) {
    const start = saved?.available_from
    const end = saved?.due_at
    const from = card.available_from ?? ''
    const available_from = parseAssignmentDate(from, 'available_from', start)
    const due_at = parseAssignmentDate(card.due_at ?? '', 'due_at', end)
    if (available_from && due_at && !isEarlier(available_from, due_at)) {
        invalid('due_at', 'Окончание должно быть позже начала доступности')
    }
    const input = String(card.time_limit_seconds ?? '')
    const time_limit_seconds = parseTestInteger(input, 'time_limit_seconds')
    return { available_from, due_at, time_limit_seconds }
}

export function getAssignmentVersion(card) {
    const { test_version_id, expected_published_version } = card
    if (!isTestUUID(test_version_id) ||
        !isTestInteger(expected_published_version)) {
        invalid('test_version_id', 'Выберите опубликованную версию теста')
    }
    return { test_version_id, expected_published_version }
}

function getCreationBody(card) {
    const { collaborator_id, test_id } = card
    if (!isTestUUID(collaborator_id)) {
        invalid('collaborator_id', 'Выберите сотрудника')
    }
    if (!isTestUUID(test_id)) {
        invalid('test_id', 'Выберите тест')
    }
    const version = getAssignmentVersion(card)
    const period = getAssignmentPeriod(card)
    return { collaborator_id, test_id, ...version, ...period }
}

// В команды попадают только поля конкретного контракта. Редакция всегда
// принадлежит сохранённой записи, в том числе при повторной выдаче.
export function getBodyByAction(action, state, input = {}) {
    const { saved, draft, original } = state
    const allowed = getAvailableActions(saved)
    if (allowed[action] !== true) {
        throw new Error('Операция недоступна для этого назначения')
    }

    const actions = getAssignmentActions()
    const card = draft ?? original
    if (action === actions.create) {
        return getCreationBody(card)
    }

    const { revision } = saved
    if (action === actions.update) {
        const period = getAssignmentPeriod(card, saved)
        return { revision, ...period }
    }

    if (action === actions.extend) {
        const due_at = parseAssignmentDate(input.due_at ?? '', 'due_at')
        if (!due_at || !isEarlier(saved.due_at, due_at)) {
            invalid('due_at', 'Укажите срок позже текущего')
        }
        return { revision, due_at }
    }

    if (action === actions.cancel) {
        const reason = input.reason?.trim()
        if (!reason) {
            invalid('reason', 'Укажите причину отмены')
        }
        return { revision, reason }
    }

    const version = getAssignmentVersion(input)
    const period = getAssignmentPeriod(input)
    return { revision, ...version, ...period }
}
