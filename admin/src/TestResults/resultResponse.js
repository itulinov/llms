import { hasQuestionText } from '../Questions/conditions.js'
import { getSourceLabels } from '../TestAssignments/AssignmentCard/helpers.js'
import { isAssignmentTime, isEarlier } from '../TestAssignments/dates.js'
import { getResultPolicies } from '../Tests/helpers.js'
import { getTestNumberText, isTestInteger, pointUnits } from '../Tests/numbers.js'
import { isPercent, isTestUUID } from '../Tests/testResponse.js'
import { getValidityStates, positiveInt64, resultUUID } from './helpers.js'

function isText(value) {
    return typeof value === 'string'
}

function hasInterval(start, finish) {
    return isAssignmentTime(start) && isAssignmentTime(finish) &&
        !isEarlier(finish, start)
}

function getFinishReasons() {
    return { submitted: 'submitted', timeout: 'timeout', deadline: 'deadline' }
}

function hasCompletion(row) {
    const reasons = getFinishReasons()
    const duration = row.duration_seconds
    if (!Number.isFinite(duration) && !JSON.isRawJSON(duration)) {
        return false
    }
    const text = getTestNumberText(duration)
    const reason = row.finish_reason
    return isText(reason) && Object.hasOwn(reasons, reason) &&
        /^\d{1,12}(\.\d{1,6})?$/.test(text)
}

function hasScore(row) {
    const score = pointUnits(row.score)
    const maximum = pointUnits(row.max_score)
    return score !== null && maximum !== null && maximum > 0n &&
        score <= maximum && isPercent(row.score_percent) &&
        (row.is_passed === null || typeof row.is_passed === 'boolean')
}

function hasTotals(row) {
    return hasScore(row) && hasCompletion(row) &&
        (row.grade === null || isText(row.grade))
}

function hasValidity(row) {
    const states = getValidityStates()
    const { validity, valid_until, server_time } = row
    if (!isAssignmentTime(server_time) ||
        valid_until !== null && !isAssignmentTime(valid_until)) {
        return false
    }
    if (validity === states.invalidated) {
        return true
    }
    const current = valid_until === null || isEarlier(server_time, valid_until)
    return validity === (current ? states.current : states.expired)
}

export function hasResultSummary(row) {
    return isTestUUID(row?.id) && isTestUUID(row.collaborator_id) &&
        isText(row.collaborator_fullname) && isTestUUID(row.test_id) &&
        isText(row.test_name) && isTestUUID(row.test_version_id) &&
        isTestInteger(row.version) && isAssignmentTime(row.finished_at) &&
        isTestUUID(row.credited_attempt_id) &&
        isTestInteger(row.credited_attempt_number) &&
        hasValidity(row) && hasTotals(row)
}

function hasInvalidation(row) {
    const states = getValidityStates()
    const { invalidated_at, invalidated_by, invalidated_by_login } = row
    if (row.validity === states.invalidated) {
        return isAssignmentTime(invalidated_at) && isTestUUID(invalidated_by) &&
            (invalidated_by_login === null || isText(invalidated_by_login)) &&
            hasQuestionText(row.invalidation_reason)
    }
    return invalidated_at === null && invalidated_by === null &&
        invalidated_by_login === null && row.invalidation_reason === null
}

function hasCardFields(row) {
    const sources = getSourceLabels()
    const policies = getResultPolicies()
    const ids = ['position_id', 'subdivision_id', 'org_id']
    const names = ['position_name', 'subdivision_name', 'org_name', 'test_code']
    const { attempts_started, credited_attempt_number, result_policy } = row
    const last = result_policy === policies.last
    return hasQuestionText(row.test_name) &&
        ids.every(key => row[key] === null || isTestUUID(row[key])) &&
        names.every(key => row[key] === null || isText(row[key])) &&
        isText(row.source_type) && Object.hasOwn(sources, row.source_type) &&
        isAssignmentTime(row.assigned_at) && isTestInteger(attempts_started) &&
        credited_attempt_number <= attempts_started &&
        (last ? credited_attempt_number === attempts_started
            : result_policy === policies.best) &&
        hasInterval(row.started_at, row.credited_started_at) &&
        hasInterval(row.credited_started_at, row.credited_finished_at) &&
        hasInterval(row.credited_finished_at, row.finished_at)
}

export function checkResultResponse(record, id, minimum = 1n) {
    const revision = positiveInt64(record?.revision)
    if (!revision || !hasResultSummary(record) || record.id !== id ||
        !hasCardFields(record) || !hasInvalidation(record)) {
        throw new Error('Не удалось прочитать карточку результата.')
    }
    if (revision < minimum) {
        throw new Error('Получена устаревшая редакция результата.')
    }
}

function sameTotals(row, saved) {
    const fields = ['is_passed', 'grade', 'finish_reason', 'score_percent']
    const duration = getTestNumberText(row.duration_seconds)
    return fields.every(key => row[key] === saved[key]) &&
        pointUnits(row.score) === pointUnits(saved.score) &&
        pointUnits(row.max_score) === pointUnits(saved.max_score) &&
        duration === getTestNumberText(saved.duration_seconds)
}

function hasAttempt(row, saved) {
    const issued = isTestInteger(row?.issued_count) ||
        row?.legacy && row.issued_count === 0
    const due = row?.effective_due_at
    if (!isTestUUID(row?.id) || row.assignment_id !== saved.id ||
        !isTestInteger(row.attempt_number) ||
        row.attempt_number > saved.attempts_started ||
        typeof row.legacy !== 'boolean' || !issued ||
        !hasInterval(row.started_at, row.finished_at) ||
        due !== null && !isAssignmentTime(due) ||
        !hasTotals(row)) {
        return false
    }
    const credited = row.id === saved.credited_attempt_id
    const byNumber = row.attempt_number === saved.credited_attempt_number
    if (row.is_credited !== credited || credited !== byNumber) {
        return false
    }
    return !credited || sameTotals(row, saved) &&
        row.started_at === saved.credited_started_at &&
        row.finished_at === saved.credited_finished_at
}

export function hasResultPage(page, query, total = page?.total) {
    const count = total === 0 ? 0n : positiveInt64(total)
    if (count === null || page?.total !== total ||
        !Array.isArray(page.items)) {
        return false
    }
    const remaining = count - BigInt(query.offset)
    if (remaining <= 0n) {
        return !page.items.length
    }
    const size = remaining < query.limit ? Number(remaining) : query.limit
    return page.items.length === size
}

export function getResultPageInfo(page, _path, offset, limit) {
    if (!Number.isSafeInteger(page?.total) ||
        !hasResultPage(page, { offset, limit })) {
        throw new Error('Не удалось прочитать список результатов.')
    }
    const ids = new Set()
    for (const row of page.items) {
        if (!hasResultSummary(row) || ids.has(row.id)) {
            throw new Error('Некорректная запись в списке результатов.')
        }
        ids.add(row.id)
    }
    return page.total
}

export function checkResultAttempts(page, query) {
    const { saved, offset, expected } = query
    const ids = new Set()
    if (!hasResultPage(page, query, saved.attempts_started)) {
        throw new Error('Не удалось прочитать историю попыток.')
    }
    for (const [index, row] of page.items.entries()) {
        const number = Number(offset) + index + 1
        if (!hasAttempt(row, saved) || row.attempt_number !== number ||
            ids.has(row.id)) {
            throw new Error('Некорректная попытка в истории результата.')
        }
        ids.add(row.id)
    }
    if (expected && !page.items.some(row => row.id === expected.attempt_id &&
        row.attempt_number === expected.attempt_number)) {
        throw new Error('На странице нет выбранной попытки.')
    }
}

function hasSection(row, number) {
    if (!isTestUUID(row?.section_id) || row.section_number !== number ||
        !isText(row.name) || !isTestInteger(row.issued_count) ||
        !Number.isInteger(row.answered_count) || row.answered_count < 0 ||
        row.answered_count > row.issued_count || !hasScore(row)) {
        return false
    }
    const { passing_percent, passing_points, is_passed } = row
    const points = passing_points !== null
    const percent = passing_percent !== null
    if (percent && (points || !isPercent(passing_percent)) ||
        points && pointUnits(passing_points) === null ||
        (percent || points) !== (is_passed !== null)) {
        return false
    }
    if (row.started_at === null) {
        return row.finished_at === null && row.finish_reason === null &&
            row.duration_seconds === null && row.answered_count === 0
    }
    return hasInterval(row.started_at, row.finished_at) && hasCompletion(row)
}

function hasSections(detail) {
    const { sections, issued_count, legacy } = detail
    const required = detail.require_all_sections
    if (!Array.isArray(sections) || typeof required !== 'boolean') {
        return false
    }
    if (!sections.length) {
        return legacy
    }
    const ids = new Set()
    let count = 0
    for (const [index, row] of sections.entries()) {
        if (!hasSection(row, index + 1)) {
            return false
        }
        const id = row.section_id.toLowerCase()
        ids.add(id)
        count += row.issued_count
    }
    return ids.size === sections.length && count === issued_count
}

export function checkResultAttempt(detail, query) {
    const { expected } = query
    if (!hasAttempt(detail, query.saved) || detail.id !== query.attemptId ||
        !hasSections(detail) ||
        expected && detail.attempt_number !== expected.attempt_number) {
        throw new Error('Не удалось прочитать попытку и результаты разделов.')
    }
    if (expected?.section_id && !expected.item_id) {
        const id = resultUUID(expected.section_id)
        if (!detail.sections.some(row => resultUUID(row.section_id) === id)) {
            throw new Error('Раздел не принадлежит выбранной попытке.')
        }
    }
}

export function checkInvalidationConfirmation(reply, request) {
    const revision = positiveInt64(request.body.revision)
    const accepted = positiveInt64(reply?.revision)
    if (!revision || accepted !== revision + 1n ||
        !isTestUUID(reply.operation_id) || reply.assignment_id !== request.id) {
        throw new Error('Не удалось подтвердить аннулирование результата.')
    }
}

export function checkInvalidatedResult(record, saved, request) {
    const states = getValidityStates()
    const links = [
        'id', 'collaborator_id', 'test_id', 'test_version_id', 'version',
        'credited_attempt_id', 'credited_attempt_number', 'valid_until',
        'attempts_started', 'result_policy', 'started_at', 'finished_at',
        'credited_started_at', 'credited_finished_at'
    ]
    const revision = positiveInt64(request.confirmation.revision)
    if (positiveInt64(record.revision) !== revision ||
        record.validity !== states.invalidated ||
        record.invalidation_reason !== request.body.reason ||
        !links.every(key => record[key] === saved[key]) ||
        !sameTotals(record, saved)) {
        throw new Error('Карточка не соответствует аннулированию результата.')
    }
}
