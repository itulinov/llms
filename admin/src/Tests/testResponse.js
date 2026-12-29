import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../Questions/helpers.js'
import { getDeadlinePolicies, getTestStatusLabels } from './helpers.js'
import { getScaleError } from './gradingScale.js'
import { isTestInteger } from './numbers.js'
import { getQuestionTypes } from '../Questions/answers.js'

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

function hasPublicationState(record) {
    const { published_version, published_at } = record
    const publication = published_version === null && published_at === null ||
        isTestInteger(published_version) && isTimestamp(published_at)
    return publication && isFlag(record.has_unpublished_changes) &&
        isFlag(record.can_publish) && isFlag(record.has_changed_questions) &&
        isFlag(record.has_archived_questions) &&
        Number.isSafeInteger(record.changed_questions_count) &&
        record.changed_questions_count >= 0
}

function hasMetadata(record) {
    const { warnings } = record
    const messages = warnings === undefined || Array.isArray(warnings) &&
        warnings.every(row => isText(row?.field) && isText(row.message))
    return hasPublicationState(record) && messages &&
        isRevision(record.revision) &&
        isTimestamp(record.created_at) && isTimestamp(record.updated_at) &&
        (record.created_by === null || isText(record.created_by)) &&
        (record.updated_by === null || isText(record.updated_by))
}

function hasFields(row, data) {
    const { name, code, passing_percent, time_limit_seconds } = row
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

function hasDisplay(display) {
    return isFlag(display?.show_section_name) &&
        isFlag(display.show_question_number) &&
        isFlag(display.show_progress) && isFlag(display.show_timer)
}

function hasSettings(data) {
    const { deadline_policy, display, results, grading_scale } = data
    const policies = getDeadlinePolicies()
    const policy = isText(deadline_policy) &&
        Object.hasOwn(policies, deadline_policy)
    const texts = isText(data.description) && isText(data.completion_message)
    return policy && texts && hasNavigation(data.navigation, false) &&
        hasDisplay(display) &&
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
    return isTestUUID(item.question_id) &&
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

function hasStructure(record, historical) {
    const ids = new Set()
    const questions = new Set()
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    let selected = 0
    if (!hasOrderedRows(record.sections, ids)) {
        return false
    }
    for (const section of record.sections) {
        const { selection_count, selection_mode, order_mode } = section
        const selection = selection_mode === 'all' && selection_count === null ||
            selection_mode === 'random' && isTestInteger(selection_count)
        const order = order_mode === 'sequential' || order_mode === 'random'
        const data = historical ? section.settings : section.data
        if (!selection || !order || !hasFields(section, data) ||
            !hasNavigation(data.navigation, true) ||
            !hasOrderedRows(section.items, ids)) {
            return false
        }
        selected += selection_count ?? section.items.length
        for (const item of section.items) {
            const content = historical
                ? isText(item.question_content) || item.question_content === null
                : item.data?.schema_version === 1
            if (!content || questions.has(item.question_id) ||
                !hasQuestion(item, types, statuses)) {
                return false
            }
            questions.add(item.question_id)
        }
    }
    if (historical) {
        return questions.size > 0
    }

    return record.sections_count === record.sections.length &&
        questions.size === record.questions_count &&
        selected === record.selected_questions_count
}

function hasTestFields(record, data) {
    const statuses = getTestStatusLabels()
    const period = record.completion_period_days
    const validity = record.result_validity_days
    return isText(record.status) && Object.hasOwn(statuses, record.status) &&
        (record.access_mode === 'assigned' || record.access_mode === 'open') &&
        (period === null || isTestInteger(period)) &&
        (validity === null || isTestInteger(validity)) &&
        hasFields(record, data) && hasSettings(data)
}

export function checkTestResponse(record, expectedId) {
    const valid = isTestUUID(record?.id) &&
        (!expectedId || record.id === expectedId) &&
        hasMetadata(record) && hasTestFields(record, record.data) &&
        hasStructure(record, false)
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

function hasPublication(row) {
    return isTestUUID(row?.id) && isTestUUID(row.test_id) &&
        isTestInteger(row.version) && isRevision(row.source_revision) &&
        isTimestamp(row.published_at) && isTestUUID(row.published_by) &&
        isText(row.published_by_login) && row.published_by_login.trim()
}

export function checkPublication(response, record, source = null) {
    const version = (record.published_version ?? 0) + 1
    const revision = source?.source_revision ?? record.revision
    const valid = hasPublication(response) && response.test_id === record.id &&
        response.version === version && response.source_revision === revision &&
        response.restored_from_version_id === (source?.id ?? null) &&
        response.id !== source?.id
    if (!valid) {
        throw new Error('Не удалось подтвердить публикацию теста.')
    }
}

function hasVersion(row) {
    if (!hasPublication(row) || !isFlag(row.is_latest)) {
        return false
    }
    const number = row.restored_from_version
    const id = row.restored_from_version_id
    return number === null && id === null ||
        isTestInteger(number) && number < row.version && isTestUUID(id)
}

export function checkVersionPage(page, path, offset) {
    const valid = Array.isArray(page?.items) && hasPublicationState(page) &&
        Number.isSafeInteger(page.total) && page.total >= 0 &&
        page.total >= offset + page.items.length &&
        (page.total === offset || page.items.length > 0) &&
        (page.published_version === null) === (page.total === 0)
    if (!valid) {
        throw new Error('Не удалось прочитать историю публикаций.')
    }
    let previous = page.published_version + 1
    for (const [index, row] of page.items.entries()) {
        const first = offset + index === 0
        if (!hasVersion(row) || 'tests/' + row.test_id + '/versions' !== path ||
            row.version >= previous || row.is_latest !== first ||
            first !== (row.version === page.published_version)) {
            throw new Error('Некорректная версия в истории публикаций.')
        }
        previous = row.version
    }
}

export function checkVersionDetails(record, row) {
    if (!hasVersion(record) || record.id !== row.id ||
        record.test_id !== row.test_id || record.version !== row.version ||
        record.source_revision !== row.source_revision ||
        !hasTestFields(record, record.settings) || !hasStructure(record, true)) {
        throw new Error('Не удалось прочитать версию теста.')
    }
}

function hasOptions(options) {
    return Array.isArray(options) && options.length > 0 &&
        options.every(row => isText(row?.id) && isText(row.text))
}

function getValidOptionsByType(question) {
    const types = getQuestionTypes()
    if (question.type === types.match) {
        return hasOptions(question.left) && hasOptions(question.right)
    }

    if (question.type === types.gap || question.type === types.numerical) {
        return true
    }

    return hasOptions(question.options)
}

export function checkPreviewStart(response, record) {
    const state = response?.state
    const question = state?.question
    const flags = state?.section_answered
    const section = record.sections[state?.section_number - 1]
    const valid = isText(response?.preview_id) && response.preview_id.trim() &&
        isRevision(response.state_version) && isTimestamp(response.server_time) &&
        (!response.test_deadline || isTimestamp(response.test_deadline)) &&
        (!response.section_deadline || isTimestamp(response.section_deadline)) &&
        state?.name === record.name && isText(question?.content) &&
        hasDisplay(state.display) && hasNavigation(state.navigation, false) &&
        Array.isArray(flags) && flags.every(isFlag) &&
        isTestInteger(state.position) && state.position <= flags.length &&
        state.sections_count === record.sections.length &&
        state.questions_count === record.selected_questions_count &&
        isTestInteger(state.question_number) &&
        Number.isSafeInteger(state.answered_count) &&
        getValidOptionsByType(question) &&
        section?.items.some(item => item.id === question.item_id &&
            item.question_type === question.type)
    if (!valid) {
        throw new Error('Не удалось прочитать данные предпросмотра.')
    }
}
