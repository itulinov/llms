import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../Questions/helpers.js'
import {
    getDeadlinePolicies,
    getResultPolicies,
    getTestBody,
    getTestDraft,
    getTestStatusLabels,
    isTestChanged
} from './helpers.js'
import { getScaleError } from './gradingScale.js'
import { getPassingModes } from './sections.js'
import {
    getTestNumberText,
    isTestInteger,
    parsePassingPointUnits
} from './numbers.js'
import { getNewerQuestion } from './structure.js'
import { getQuestionTypes } from '../Questions/answers.js'
import {
    getConditionOperators,
    getNumericOperatorLabels,
    getTextOperatorLabels,
    hasQuestionText
} from '../Questions/conditions.js'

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

export function isPercent(value) {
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

function isPassingPoints(value) {
    if (!Number.isFinite(value) && !JSON.isRawJSON(value)) {
        return false
    }
    const text = getTestNumberText(value)
    try {
        return parsePassingPointUnits(text) !== null
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        return false
    }
}

function hasThreshold(row, data) {
    const { passing_percent, passing_points } = row
    const map = data.navigation?.show_question_map
    if (data.schema_version === 1) {
        return data.passing_mode === undefined && data.attempts === undefined &&
            map === undefined && passing_points == null
    }
    const modes = getPassingModes()
    const mode = data.passing_mode
    return data.schema_version === 2 && isText(mode) &&
        Object.hasOwn(modes, mode) && (map == null || isFlag(map)) &&
        (passing_percent === null || mode === modes.percent) &&
        (passing_points == null || mode === modes.points &&
            isPassingPoints(passing_points))
}

function hasFields(row, data) {
    const { name, code, passing_percent, time_limit_seconds } = row
    return isText(name) && name.trim() && (code === null || isText(code)) &&
        (passing_percent === null || isPercent(passing_percent)) &&
        (time_limit_seconds === null || isTestInteger(time_limit_seconds)) &&
        isText(data?.instructions) && hasThreshold(row, data)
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

function hasAttempts(data) {
    if (data.schema_version === 1) {
        return true
    }
    const rules = getResultPolicies()
    const attempts = data.attempts
    const seconds = attempts?.interval_seconds
    const policy = attempts?.result_policy
    return isTestInteger(attempts?.limit) && isFlag(attempts.allow_after_pass) &&
        (seconds === 0 || isTestInteger(seconds)) &&
        isText(policy) && Object.hasOwn(rules, policy) &&
        isFlag(attempts.reselect_questions)
}

function hasSettings(data) {
    const { deadline_policy, display, results, grading_scale } = data
    const policies = getDeadlinePolicies()
    const policy = isText(deadline_policy) &&
        Object.hasOwn(policies, deadline_policy)
    const texts = isText(data.description) && isText(data.completion_message)
    return policy && texts && hasAttempts(data) &&
        hasNavigation(data.navigation, false) &&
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

function hasPlacement(item, version) {
    const inherited = item.default_max_answer_attempts
    const override = item.max_answer_attempts
    return item.data?.schema_version === 1 &&
        (inherited === undefined || isTestInteger(inherited)) &&
        (override == null || version === 2 && isTestInteger(override))
}

function hasPublishedThreshold(row, section = false) {
    const { settings } = row
    if (settings.schema_version === 1) {
        return section || row.passing_percent !== null
    }

    const modes = getPassingModes()
    if (settings.passing_mode === modes.points) {
        return row.passing_points != null
    }

    return settings.passing_mode === modes.none || row.passing_percent !== null
}

function getPublishedItemCheck(record) {
    // В административной выдаче нет документа вопроса, эталонов
    // и произвольных параметров размещения.
    const fields = new Set([
        'id', 'sort_order', 'is_required', 'question_id', 'question_code',
        'question_title', 'question_type', 'question_content', 'question_status',
        'question_revision', 'points', 'points_source', 'default_points',
        'effective_points', 'default_max_answer_attempts', 'max_answer_attempts',
        'effective_max_answer_attempts'
    ])
    // В 1/1 оба лимита отсутствуют. В 2/2 и 3/3 они есть у всех
    // размещений, в том числе у вопросов версии 1 до случайной выборки.
    const extended = record.settings.schema_version === 2
    const first = record.sections[0]?.items?.[0]
    const limits = extended || first?.default_max_answer_attempts !== undefined

    return function checkItem(item) {
        const keys = Object.keys(item)
        const content = item.question_content
        if (!keys.every(key => fields.has(key)) ||
            content !== null && !isText(content)) {
            return false
        }
        const inherited = item.default_max_answer_attempts
        const override = item.max_answer_attempts
        const effective = item.effective_max_answer_attempts
        if (!limits) {
            return inherited === undefined && effective === undefined &&
                override == null
        }
        const expected = override ?? inherited
        return isTestInteger(inherited) && effective === expected &&
            (override == null || extended && isTestInteger(override))
    }
}

function hasStructure(record, historical) {
    const ids = new Set()
    const questions = new Set()
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    const settings = historical ? record.settings : record.data
    let selected = 0
    if (!hasOrderedRows(record.sections, ids)) {
        return false
    }
    const checkItem = historical
        ? getPublishedItemCheck(record)
        : item => hasPlacement(item, settings.schema_version)
    for (const section of record.sections) {
        const { selection_count, selection_mode, order_mode } = section
        const selection = selection_mode === 'all' && selection_count === null ||
            selection_mode === 'random' && isTestInteger(selection_count)
        const order = order_mode === 'sequential' || order_mode === 'random'
        const data = historical ? section.settings : section.data
        if (!selection || !order || !hasFields(section, data) ||
            data.schema_version > settings.schema_version ||
            data.attempts !== undefined ||
            !hasNavigation(data.navigation, true) ||
            !hasOrderedRows(section.items, ids)) {
            return false
        }
        if (historical && (!hasPublishedThreshold(section, true) ||
            section.data !== undefined || !section.items.length ||
            selection_count > section.items.length)) {
            return false
        }
        selected += selection_count ?? section.items.length
        for (const item of section.items) {
            if (!checkItem(item) || questions.has(item.question_id) ||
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

function hasDowngrade(previous, record) {
    if (!previous || previous.data.schema_version === 1) {
        return false
    }
    if (record.data.schema_version === 1) {
        return true
    }
    const extended = new Set()
    for (const section of previous.sections) {
        if (section.data.schema_version === 2) {
            extended.add(section.id)
        }
    }
    return record.sections.some(section =>
        section.data.schema_version === 1 && extended.has(section.id))
}

export function checkTestResponse(record, expectedId, previous) {
    const valid = isTestUUID(record?.id) &&
        (!expectedId || record.id === expectedId) &&
        hasMetadata(record) && hasTestFields(record, record.data) &&
        hasStructure(record, false) && !hasDowngrade(previous, record)
    if (!valid) {
        throw new Error('Не удалось прочитать карточку теста.')
    }
}

// Восстанавливаем опущенные Go поля с null только в известных местах.
// Дополнительные параметры размещений сравниваем целиком, включая null.
export function checkTestWrite(record, id, body) {
    checkTestResponse(record, id)
    const { revision, ...input } = body
    const draft = getTestDraft(record)
    const saved = getTestBody(draft, record)
    delete saved.revision
    if (record.revision < (revision ?? 1) || isTestChanged(saved, input)) {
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
        record.data !== undefined || !hasTestFields(record, record.settings) ||
        !hasPublishedThreshold(record) || !hasStructure(record, true)) {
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

    const choice = question.type === types.single ||
        question.type === types.multiple
    return (choice || question.type === types.order) &&
        hasOptions(question.options)
}

function getValidAnswerByType(question, answer) {
    if (!answer || typeof answer !== 'object') {
        return false
    }
    const keys = Object.keys(answer)
    if (keys.length !== 1) {
        return false
    }
    const types = getQuestionTypes()
    const { type } = question
    if (type === types.gap) {
        return hasQuestionText(answer.text)
    }

    if (type === types.numerical) {
        return Number.isFinite(answer.value)
    }

    if (type === types.match) {
        return Array.isArray(answer.pairs) &&
            answer.pairs.length === question.left.length &&
            answer.pairs.every(pair =>
                isText(pair?.left_id) && isText(pair.right_id))
    }

    const options = question.options.map(option => option.id)
    const issued = new Set(options)
    if (type === types.single) {
        return issued.has(answer.option_id)
    }

    const order = type === types.order
    const ids = order ? answer.ordered_ids : answer.option_ids
    return Array.isArray(ids) && ids.length > 0 &&
        (!order || ids.length === options.length) &&
        ids.every(id => issued.delete(id))
}

function hasQuestionClock(response) {
    const { state, question_deadline, server_time } = response
    if (question_deadline === undefined) {
        return state.time_expired === undefined
    }

    if (!isTimestamp(question_deadline) || !isFlag(state.time_expired) ||
        !isFlag(state.answer_locked) || !Array.isArray(state.section_expired)) {
        return false
    }
    // У сервера точность выше миллисекунды, на границе доверяем флагу.
    const deadline = Date.parse(question_deadline)
    const now = Date.parse(server_time)
    return state.time_expired ? deadline <= now : deadline >= now
}

function hasAttemptState(state) {
    const {
        answer_locked,
        attempts_used,
        attempts_remaining,
        section_expired,
        time_expired
    } = state
    const limit = state.question.max_attempts
    const index = state.position - 1
    if (section_expired !== undefined && (!Array.isArray(section_expired) ||
        section_expired.length !== state.section_answered.length ||
        !section_expired.every(isFlag))) {
        return false
    }
    const expired = Boolean(time_expired)
    if (Boolean(section_expired?.[index]) !== expired ||
        expired && answer_locked !== true) {
        return false
    }

    if (limit === undefined || limit === 1) {
        const validLock = answer_locked === undefined || answer_locked === expired
        return attempts_used === undefined && attempts_remaining === undefined &&
            validLock
    }

    const answered = attempts_used > 0
    return isTestInteger(limit) &&
        Number.isInteger(attempts_used) && attempts_used >= 0 &&
        attempts_used <= limit && attempts_remaining === limit - attempts_used &&
        answered === (state.answer !== null) &&
        answered === state.section_answered[index] &&
        isFlag(answer_locked) && (attempts_remaining > 0 || answer_locked) &&
        (!answer_locked || answered || expired)
}

function hasAssignment(response, record) {
    const { data } = record
    const { assignment, state, credited_result, server_time } = response
    if (data.schema_version === 1) {
        return assignment === undefined && credited_result === undefined
    }
    if (!assignment || !data.attempts) {
        return false
    }
    const {
        attempt_number,
        attempt_limit,
        attempts_remaining,
        can_start_next,
        next_attempt_at,
        start_before,
        is_final,
        ...extra
    } = assignment
    const remaining = attempt_limit - attempt_number
    const fields = Object.keys(extra)
    if (fields.length ||
        !isTestInteger(attempt_number) || !isTestInteger(attempt_limit) ||
        attempt_limit !== data.attempts.limit || remaining < 0 ||
        attempts_remaining !== (is_final ? 0 : remaining) ||
        !isFlag(can_start_next) || !isFlag(is_final)) {
        return false
    }
    const needsBoundary = can_start_next && record.completion_period_days != null
    if (needsBoundary) {
        // Для require_full_time сервер учитывает ещё и доли миллисекунды.
        if (!isTimestamp(start_before) ||
            Date.parse(start_before) < Date.parse(server_time)) {
            return false
        }
    }
    if (!needsBoundary && start_before !== undefined) {
        return false
    }
    if (state) {
        return !can_start_next && !is_final && next_attempt_at === undefined &&
            credited_result === undefined
    }
    if (is_final) {
        return !can_start_next && next_attempt_at === undefined
    }
    if (!remaining) {
        return false
    }
    if (can_start_next) {
        return next_attempt_at === undefined
    }

    const interval = data.attempts.interval_seconds
    const delay = Date.parse(next_attempt_at) - Date.parse(server_time)
    // Даты в Go могут отличаться на долю миллисекунды.
    return isTimestamp(next_attempt_at) && interval > 0 &&
        delay >= 0 && delay <= interval * 1000
}

export function checkPreviewStart(response, record, questions) {
    const state = response?.state
    const question = state?.question
    const flags = state?.section_answered
    const section = record.sections[state?.section_number - 1]
    const item = section?.items.find(row => row.id === question?.item_id)
    const newer = item && getNewerQuestion(item, questions)
    const type = newer?.type ?? item?.question_type
    const valid = isText(response?.preview_id) && response.preview_id.trim() &&
        !('result' in response) && hasAssignment(response, record) &&
        isRevision(response.state_version) && isTimestamp(response.server_time) &&
        (response.test_deadline == null || isTimestamp(response.test_deadline)) &&
        (response.section_deadline == null ||
            isTimestamp(response.section_deadline)) &&
        state?.name === record.name && isText(question?.content) &&
        (question.hint === undefined || isText(question.hint)) &&
        (state.section_name === undefined || isText(state.section_name)) &&
        isText(state.section_instructions) &&
        hasDisplay(state.display) && hasNavigation(state.navigation, false) &&
        (state.navigation.show_question_map === undefined ||
            isFlag(state.navigation.show_question_map)) &&
        Array.isArray(flags) && flags.every(isFlag) &&
        isTestInteger(state.position) && state.position <= flags.length &&
        state.sections_count === record.sections.length &&
        state.questions_count === record.selected_questions_count &&
        isTestInteger(state.question_number) &&
        Number.isSafeInteger(state.answered_count) &&
        item && type === question.type && getValidOptionsByType(question) &&
        hasQuestionClock(response) && hasAttemptState(state) &&
        (state.answer === null || getValidAnswerByType(question, state.answer))
    if (!valid) {
        throw new Error('Не удалось прочитать данные предпросмотра.')
    }
}

export function isOperand(value) {
    return isDecimal(value, 6) && Math.abs(value) <= 999999999.999999
}

export function getValidConditionByType(type, condition) {
    if (!isText(condition?.operator)) {
        return false
    }
    const types = getQuestionTypes()
    const { operator, text, value, upper_bound, tolerance } = condition
    const keys = Object.keys(condition)
    if (type === types.gap) {
        const labels = getTextOperatorLabels()
        return keys.length === 2 && Object.hasOwn(labels, operator) &&
            hasQuestionText(text)
    }

    const labels = getNumericOperatorLabels()
    if (type !== types.numerical || !Object.hasOwn(labels, operator) ||
        !isOperand(value)) {
        return false
    }

    const operators = getConditionOperators()
    if (operator === operators.range) {
        return keys.length === 3 && isOperand(upper_bound) && upper_bound >= value
    }

    if (operator === operators.tolerance) {
        return keys.length === 3 && isOperand(tolerance) && tolerance >= 0
    }

    return keys.length === 2
}

function hasReview(row) {
    if (!isText(row?.item_id) || !isText(row.content) ||
        !getValidOptionsByType(row) ||
        (row.feedback !== undefined && !isText(row.feedback))) {
        return false
    }
    const { answer, is_correct, correct_answers, correct_conditions } = row
    if (correct_answers === undefined && correct_conditions === undefined) {
        return answer === undefined && is_correct === undefined &&
            row.explanation === undefined
    }
    const valid = answer === null
        ? is_correct === null
        : isFlag(is_correct) && getValidAnswerByType(row, answer)
    if (!valid || row.explanation !== undefined && !isText(row.explanation)) {
        return false
    }
    if (correct_conditions !== undefined) {
        const validCondition = item => getValidConditionByType(row.type, item)
        return correct_answers === undefined &&
            Array.isArray(correct_conditions) && correct_conditions.length > 0 &&
            correct_conditions.every(validCondition)
    }

    return Array.isArray(correct_answers) && correct_answers.length > 0 &&
        correct_answers.every(value => getValidAnswerByType(row, value))
}

function hasScore(row) {
    if (!row || typeof row !== 'object' || Array.isArray(row)) {
        return false
    }
    const { score, max_score, score_percent, grade, is_passed } = row
    // У больших сумм parseTestJSON сохраняет исходную десятичную запись.
    const amount = value => Number.isFinite(value) || JSON.isRawJSON(value)
    const points = score === undefined && max_score === undefined ||
        amount(score) && amount(max_score)
    return points && (is_passed === undefined || isFlag(is_passed)) &&
        (score_percent === undefined || isPercent(score_percent)) &&
        (grade === undefined || isText(grade))
}

function hasSectionResult(section) {
    return hasScore(section) &&
        (section.name === undefined || isText(section.name)) &&
        (section.review === undefined ||
            Array.isArray(section.review) && section.review.every(hasReview))
}

export function checkPreviewResult(result) {
    const valid = isText(result?.completion_message) && hasScore(result) &&
        (result.sections === undefined ||
            Array.isArray(result.sections) &&
            result.sections.every(hasSectionResult))
    if (!valid) {
        throw new Error('Не удалось прочитать результат предпросмотра.')
    }
}

function hasPassingThreshold(row) {
    return row.passing_percent != null || row.passing_points != null
}

function getScoreKeys(settings, passed, graded = false) {
    const fields = passed ? ['is_passed'] : []
    if (settings.show_points) {
        fields.push('score', 'max_score')
    }
    if (settings.show_percent) {
        fields.push('score_percent')
    }
    if (settings.show_grade && graded) {
        fields.push('grade')
    }
    return fields
}

function hasVisibleFields(row, required, extra) {
    const keys = Object.keys(row)
    return required.every(key => Object.hasOwn(row, key)) &&
        keys.every(key => required.includes(key) || extra.includes(key))
}

function hasVisibleSection(section, settings, source) {
    const passed = hasPassingThreshold(source)
    const required = getScoreKeys(settings, passed)
    if (!hasSectionResult(section) ||
        !hasVisibleFields(section, required, ['name', 'review'])) {
        return false
    }
    if (!section.review) {
        return true
    }
    if (!settings.show_correct_answers && !settings.show_feedback) {
        return false
    }
    return section.review.every(row =>
        (settings.show_correct_answers || row.answer === undefined) &&
        (settings.show_feedback || row.feedback === undefined &&
            row.explanation === undefined))
}

function sameIndicator(a, b) {
    return a === b || JSON.isRawJSON(a) && JSON.isRawJSON(b) &&
        a.rawJSON === b.rawJSON
}

function hasCreditedResult(response, record) {
    const { assignment, result, credited_result: credit } = response
    const { results, attempts, require_all_sections, grading_scale } = record.data
    if (!results.show_result) {
        const keys = Object.keys(result)
        return keys.length === 1 && credit === undefined
    }
    const policies = getResultPolicies()
    const latest = assignment.attempt_number
    const number = credit?.attempt_number
    const passed = hasPassingThreshold(record) ||
        require_all_sections && record.sections.some(hasPassingThreshold)
    const required = getScoreKeys(results, passed, grading_scale.enabled)
    if (!isTestInteger(number) || number > latest || !hasScore(credit) ||
        attempts.result_policy === policies.last && number !== latest ||
        !hasVisibleFields(result, required, ['completion_message']) ||
        !hasVisibleFields(credit, required, ['attempt_number', 'sections'])) {
        return false
    }
    if (number === latest &&
        !required.every(key => sameIndicator(result[key], credit[key]))) {
        return false
    }
    const { sections } = credit
    if (!assignment.is_final) {
        return sections === undefined
    }
    const count = record.sections.length
    const valid = (row, i) => hasVisibleSection(row, results, record.sections[i])
    return Array.isArray(sections) && sections.length === count &&
        sections.every(valid)
}

export function checkPreviewOutcome(response, record) {
    checkPreviewResult(response.result)
    if (!hasAssignment(response, record) ||
        response.test_deadline !== undefined ||
        response.section_deadline !== undefined ||
        response.question_deadline !== undefined ||
        response.assignment && !hasCreditedResult(response, record)) {
        throw new Error('Не удалось прочитать итог назначения предпросмотра.')
    }
}
