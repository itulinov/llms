import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../Questions/helpers.js'
import { getDeadlinePolicies, getTestStatusLabels } from './helpers.js'
import { getScaleError } from './gradingScale.js'
import { isTestInteger } from './numbers.js'

export function isTestUUID(value) {
    const uuid = /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/i
    return typeof value === 'string' && uuid.test(value)
}

function isText(value) {
    return typeof value === 'string'
}

function isFlag(value) {
    return typeof value === 'boolean'
}

function isTimestamp(value) {
    const time = isText(value) ? Date.parse(value) : NaN
    return Number.isFinite(time)
}

function isRevision(value) {
    return Number.isSafeInteger(value) && value > 0
}

function isDecimal(value, scale) {
    if (!Number.isFinite(value)) {
        return false
    }
    const fixed = value.toFixed(scale)
    return Number(fixed) === value
}

function isPercent(value) {
    return isDecimal(value, 2) && value >= 0 && value <= 100
}

function isPoints(value) {
    return isDecimal(value, 4) && value >= 0.0001 && value <= 99999999.9999
}

function hasMetadata(record) {
    const { published_version, published_at, warnings } = record
    const publication = published_version === null && published_at === null ||
        isTestInteger(published_version) && isTimestamp(published_at)
    const messages = warnings === undefined || Array.isArray(warnings) &&
        warnings.every(row => isText(row?.field) && isText(row.message))
    return publication && messages && isRevision(record.revision) &&
        isTimestamp(record.created_at) && isTimestamp(record.updated_at) &&
        (record.created_by === null || isText(record.created_by)) &&
        (record.updated_by === null || isText(record.updated_by)) &&
        isFlag(record.has_unpublished_changes) && isFlag(record.can_publish) &&
        isFlag(record.has_changed_questions) &&
        isFlag(record.has_archived_questions) &&
        Number.isSafeInteger(record.changed_questions_count) &&
        record.changed_questions_count >= 0
}

function hasFields(row) {
    const { name, code, passing_percent, time_limit_seconds, data } = row
    return isText(name) && name.trim() && (code === null || isText(code)) &&
        (passing_percent === null || isPercent(passing_percent)) &&
        (time_limit_seconds === null || isTestInteger(time_limit_seconds)) &&
        data?.schema_version === 1 && isText(data.instructions)
}

function hasNavigation(nav, inherit) {
    const mode = nav?.mode
    return (mode === 'sequential' || mode === 'free' || inherit && mode === null)
        && (isFlag(nav.allow_back) || inherit && nav.allow_back === null)
        && (isFlag(nav.allow_skip) || inherit && nav.allow_skip === null)
}

function hasSettings(data) {
    const { deadline_policy, display, results, grading_scale } = data
    const policies = getDeadlinePolicies()
    const policy = isText(deadline_policy) &&
        Object.hasOwn(policies, deadline_policy)
    const texts = isText(data.description) && isText(data.completion_message)
    return policy && texts && hasNavigation(data.navigation, false) &&
        isFlag(display?.show_section_name) &&
        isFlag(display.show_question_number) &&
        isFlag(display.show_progress) && isFlag(display.show_timer) &&
        isFlag(results?.show_result) && isFlag(results.show_points) &&
        isFlag(results.show_percent) && isFlag(results.show_grade) &&
        isFlag(results.show_correct_answers) && isFlag(results.show_feedback) &&
        isFlag(data.require_all_sections) && isFlag(grading_scale?.enabled) &&
        Array.isArray(grading_scale.boundaries) &&
        grading_scale.boundaries.every(row => {
            return isPercent(row?.percent) && isText(row.grade)
        }) && !getScaleError(grading_scale)
}

function hasOrderedRows(rows, ids) {
    if (!Array.isArray(rows)) {
        return false
    }
    let previous = 0
    for (const row of rows) {
        if (!isTestUUID(row?.id) || ids.has(row.id) ||
            !isTestInteger(row.sort_order) || row.sort_order <= previous) {
            return false
        }
        ids.add(row.id)
        previous = row.sort_order
    }
    return true
}

function hasQuestion(item, types, statuses) {
    const source = item.points === null ? 'question' : 'test'
    return isTestUUID(item.question_id) && item.data?.schema_version === 1 &&
        isFlag(item.is_required) &&
        (item.question_code === null || isText(item.question_code)) &&
        isText(item.question_title) && isRevision(item.question_revision) &&
        isText(item.question_type) && Object.hasOwn(types, item.question_type) &&
        isText(item.question_status) &&
        Object.hasOwn(statuses, item.question_status) &&
        isPoints(item.default_points) &&
        (item.points === null || isPoints(item.points)) &&
        item.points_source === source &&
        item.effective_points === (item.points ?? item.default_points)
}

function hasStructure(record) {
    const ids = new Set()
    const questions = new Set()
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    let selected = 0
    if (!hasOrderedRows(record.sections, ids) ||
        record.sections_count !== record.sections.length) {
        return false
    }
    for (const section of record.sections) {
        const { selection_count, selection_mode, order_mode } = section
        const selection = selection_mode === 'all' && selection_count === null ||
            selection_mode === 'random' && isTestInteger(selection_count)
        const order = order_mode === 'sequential' || order_mode === 'random'
        if (!selection || !order || !hasFields(section) ||
            !hasNavigation(section.data.navigation, true) ||
            !hasOrderedRows(section.items, ids)) {
            return false
        }
        selected += selection_count ?? section.items.length
        for (const item of section.items) {
            if (questions.has(item.question_id) ||
                !hasQuestion(item, types, statuses)) {
                return false
            }
            questions.add(item.question_id)
        }
    }
    return questions.size === record.questions_count &&
        selected === record.selected_questions_count
}

export function checkTestResponse(record, expectedId) {
    const statuses = getTestStatusLabels()
    const period = record?.completion_period_days
    const validity = record?.result_validity_days
    const valid = isTestUUID(record?.id) &&
        (!expectedId || record.id === expectedId) &&
        isText(record.status) && Object.hasOwn(statuses, record.status) &&
        (record.access_mode === 'assigned' || record.access_mode === 'open') &&
        (period === null || isTestInteger(period)) &&
        (validity === null || isTestInteger(validity)) &&
        hasMetadata(record) && hasFields(record) &&
        hasSettings(record.data) && hasStructure(record)
    if (!valid) {
        throw new Error('Не удалось прочитать карточку теста.')
    }
}

// Успешный POST или PUT должен вернуть отправленный состав и правки.
// В ответе дополнительно есть сведения банка вопросов и публикации,
// а порядок ключей объектов после записи в JSONB может измениться.
function hasInput(record, input) {
    if (input === record) {
        return true
    }
    if (!input || !record || typeof input !== 'object' ||
        typeof record !== 'object') {
        return false
    }
    if (Array.isArray(input)) {
        return Array.isArray(record) && record.length === input.length &&
            input.every((item, index) => hasInput(record[index], item))
    }
    const keys = Object.keys(input)
    return keys.every(key => hasInput(record[key], input[key]))
}

export function checkTestWrite(record, id, body) {
    checkTestResponse(record, id)
    const { revision, ...input } = body
    if (record.revision < (revision ?? 1) || !hasInput(record, input)) {
        throw new Error('В ответе сервера отсутствуют отправленные изменения.')
    }
}

export function checkPublication(response, record) {
    const version = (record.published_version ?? 0) + 1
    const valid = isTestUUID(response?.id) && response.test_id === record.id &&
        response.version === version &&
        response.source_revision === record.revision &&
        response.restored_from_version_id === null &&
        isTimestamp(response.published_at) && isTestUUID(response.published_by) &&
        isText(response.published_by_login) && response.published_by_login.trim()
    if (!valid) {
        throw new Error('Не удалось подтвердить публикацию теста.')
    }
}

export function checkPreviewStart(response, record) {
    const state = response?.state
    const question = state?.question
    const valid = isText(response?.preview_id) && response.preview_id.trim() &&
        isRevision(response.state_version) && isTimestamp(response.server_time) &&
        state?.name === record.name && isText(question?.content) &&
        record.sections.some(section => {
            return section.items.some(item => item.id === question.item_id)
        })
    if (!valid) {
        throw new Error('Не удалось прочитать данные предпросмотра.')
    }
}
