import { newAnswerId as newUUID } from '../Questions/answers.js'
import { getGradingScaleBody } from './gradingScale.js'
import { getPassingModes, parseSelectionCount } from './sections.js'
import { mergeTestQuestions } from './structure.js'
import {
    formatTestMinutes,
    getTestNumberText,
    parsePassingPoints,
    parseTestInteger,
    parseTestInterval,
    parseTestJSON,
    parseTestMinutes,
    parseTestPercent,
    parseTestPoints
} from './numbers.js'

export function getTestStatusLabels() {
    return {
        draft: 'Черновик',
        active: 'Активный',
        closed: 'Закрытый',
        archive: 'Архивный'
    }
}

export function getDeadlinePolicies() {
    return {
        hard: 'hard',
        soft: 'soft',
        require_full_time: 'require_full_time'
    }
}

const publicationDate = new Intl.DateTimeFormat('ru-RU')

export function formatTestPublication(record) {
    const { published_version, published_at } = record
    if (published_version == null) {
        return 'Не публиковался'
    }
    const date = new Date(published_at)
    const day = publicationDate.format(date)
    return 'Версия ' + published_version + ' от ' + day
}

export function getResultPolicies() {
    return { best: 'best', last: 'last' }
}

export function defaultAttempts() {
    const policies = getResultPolicies()
    return {
        limit: 1,
        allow_after_pass: false,
        interval_seconds: 0,
        result_policy: policies.best,
        reselect_questions: true
    }
}

export function newTestSection(name = 'Основной', version = 2) {
    const id = newUUID()
    const section = {
        id,
        name,
        code: null,
        sort_order: 1,
        selection_mode: 'all',
        selection_count: null,
        order_mode: 'sequential',
        passing_percent: null,
        time_limit_seconds: null,
        data: {
            schema_version: version,
            instructions: '',
            navigation: { mode: null, allow_back: null, allow_skip: null }
        },
        items: []
    }
    if (version === 2) {
        const modes = getPassingModes()
        section.passing_points = null
        section.data.passing_mode = modes.none
        section.data.navigation.show_question_map = null
    }
    return section
}

export function newTest(version = 2) {
    const createKey = newUUID()
    const main = newTestSection('Основной', version)
    const policies = getDeadlinePolicies()
    const record = {
        createKey,
        name: '',
        code: null,
        status: 'draft',
        access_mode: 'assigned',
        passing_percent: null,
        time_limit_seconds: null,
        completion_period_days: null,
        result_validity_days: null,
        data: {
            schema_version: version,
            description: '',
            instructions: '',
            completion_message: '',
            navigation: {
                mode: 'sequential',
                allow_back: true,
                allow_skip: true
            },
            display: {
                show_section_name: true,
                show_question_number: true,
                show_progress: true,
                show_timer: true
            },
            results: {
                show_result: true,
                show_points: true,
                show_percent: true,
                show_grade: true,
                show_correct_answers: false,
                show_feedback: false
            },
            deadline_policy: policies.hard,
            require_all_sections: false,
            grading_scale: { enabled: false, boundaries: [] }
        },
        sections: [main]
    }
    if (version === 2) {
        const modes = getPassingModes()
        record.passing_points = null
        record.data.passing_mode = modes.percent
        record.data.attempts = defaultAttempts()
        record.data.navigation.show_question_map = null
    }
    return record
}

// Отдельный справочник в формате question-options. Идентификатор вопроса
// сохраняет смысл и при перемещении или замене размещения.
export function getTestQuestions(record) {
    const questions = {}
    for (const section of record.sections) {
        for (const item of section.items) {
            questions[item.question_id] = {
                id: item.question_id,
                code: item.question_code,
                title: item.question_title,
                type: item.question_type,
                status: item.question_status,
                revision: item.question_revision,
                default_points: item.default_points,
                default_max_answer_attempts: item.default_max_answer_attempts
            }
        }
    }
    return questions
}

function getDraftFields(row, section = false) {
    const percent = String(row.passing_percent ?? '')
    const points = getTestNumberText(row.passing_points)
    const minutes = formatTestMinutes(row.time_limit_seconds)
    const data = structuredClone(row.data)
    if (data.schema_version === 1) {
        const modes = getPassingModes()
        data.passing_mode = section && !percent ? modes.none : modes.percent
    }
    data.navigation.show_question_map ??= null
    return {
        name: row.name,
        code: row.code ?? '',
        passing_percent: percent,
        passing_points: points,
        time_limit_minutes: minutes,
        data
    }
}

function getItemDraft(item) {
    const { id, question_id, is_required } = item
    const points = String(item.points ?? '')
    const max_answer_attempts = String(item.max_answer_attempts ?? '')
    // structuredClone не поддерживает JSON.rawJSON.
    const json = JSON.stringify(item.data)
    const data = parseTestJSON(json)
    return { id, question_id, is_required, points, max_answer_attempts, data }
}

export function getSectionDraft(section) {
    const { id, selection_mode, order_mode } = section
    const fields = getDraftFields(section, true)
    const selection_count = String(section.selection_count ?? '')
    const items = section.items.map(getItemDraft)
    return { id, ...fields, selection_mode, selection_count, order_mode, items }
}

export function getTestDraft(record) {
    const { status, access_mode } = record
    const fields = getDraftFields(record)
    const attempts = fields.data.attempts ?? defaultAttempts()
    const limit = String(attempts.limit)
    const interval_seconds = String(attempts.interval_seconds)
    fields.data.attempts = { ...attempts, limit, interval_seconds }
    for (const boundary of fields.data.grading_scale.boundaries) {
        boundary.percent = String(boundary.percent)
    }
    const completion_period_days = String(record.completion_period_days ?? '')
    const result_validity_days = String(record.result_validity_days ?? '')
    const sections = record.sections.map(getSectionDraft)
    return {
        ...fields,
        status,
        access_mode,
        completion_period_days,
        result_validity_days,
        sections
    }
}

// JSONB может менять порядок ключей. В массивах важен каждый индекс,
// в черновике — и незавершённые строки, включая нули и разделитель.
function sameValue(before, after) {
    if (before === after) {
        return true
    }
    if (!before || !after ||
        typeof before !== 'object' || typeof after !== 'object' ||
        Array.isArray(before) !== Array.isArray(after)) {
        return false
    }
    if (JSON.isRawJSON(before) || JSON.isRawJSON(after)) {
        return JSON.isRawJSON(before) && JSON.isRawJSON(after) &&
            before.rawJSON === after.rawJSON
    }
    const keys = Object.keys(before)
    const next = Object.keys(after)
    return keys.length === next.length && keys.every(key =>
        Object.hasOwn(after, key) && sameValue(before[key], after[key]))
}

export function isTestChanged(original, card) {
    return !sameValue(original, card)
}

function getAttemptsBody(input) {
    const { interval_unit, ...attempts } = input
    const limit = parseTestInteger(input.limit, 'data.attempts.limit', true)
    const seconds = input.interval_seconds
    const interval_seconds = parseTestInterval(seconds, interval_unit)
    return { ...attempts, limit, interval_seconds }
}

function needsExtendedData(row, saved) {
    return saved?.data.schema_version === 2 || row.data.schema_version === 2 ||
        row.data.navigation.show_question_map != null
}

function getSectionVersion(section, saved) {
    const modes = getPassingModes()
    const mode = section.data.passing_mode
    // В версии 1 пустой процент раздела всегда означал отсутствие условия.
    const missing = mode === modes.percent && !section.passing_percent.trim()
    const extended = needsExtendedData(section, saved)
    return extended || mode === modes.points || missing ? 2 : 1
}

function getTestVersion(card, saved, attempts, sections) {
    const modes = getPassingModes()
    const initial = defaultAttempts()
    const extended = needsExtendedData(card, saved.id ? saved : null)
    if (extended || card.data.passing_mode !== modes.percent ||
        !sameValue(attempts, initial)) {
        return 2
    }
    for (const section of sections) {
        if (section.data.schema_version === 2 ||
            section.items.some(item => item.max_answer_attempts !== null)) {
            return 2
        }
    }
    return 1
}

function getBodyFields(row, saved, prefix, version) {
    const modes = getPassingModes()
    const mode = row.data.passing_mode
    const percent = mode === modes.percent
        ? parseTestPercent(row.passing_percent, prefix + 'passing_percent')
        : null
    const field = prefix + 'time_limit_seconds'
    const seconds = saved?.time_limit_seconds
    const duration = parseTestMinutes(row.time_limit_minutes, field, seconds)
    const navigation = { ...row.data.navigation }
    const data = { ...row.data, schema_version: version, navigation }
    const fields = {
        name: row.name,
        code: row.code || (saved?.code === '' ? '' : null),
        passing_percent: percent,
        time_limit_seconds: duration,
        data
    }
    if (version === 1) {
        delete data.passing_mode
        delete data.attempts
        delete navigation.show_question_map
        return fields
    }
    navigation.show_question_map ??= null
    fields.passing_points = mode === modes.points
        ? parsePassingPoints(row.passing_points, prefix + 'passing_points')
        : null
    return fields
}

// В черновике порядок задаёт массив. Если состав и порядок прежние,
// не меняем разреженные номера строк, полученные с сервера.
function getOrder(rows, saved) {
    const same = rows.length === saved?.length &&
        rows.every((row, i) => row.id === saved[i].id)
    return rows.map((row, i) => same ? saved[i].sort_order : i + 1)
}

function getSectionBody(section, saved, index, sort_order) {
    const { id, selection_mode, order_mode } = section
    const prefix = 'sections[' + index + '].'
    const version = getSectionVersion(section, saved)
    const fields = getBodyFields(section, saved, prefix, version)
    const field = prefix + 'selection_count'
    const selection_count = parseSelectionCount(section, field)
    const order = getOrder(section.items, saved?.items)
    const items = section.items.map((item, i) => {
        const { id, question_id, is_required, data } = item
        const path = prefix + 'items[' + i + '].'
        const points = parseTestPoints(item.points, path + 'points')
        const field = path + 'max_answer_attempts'
        const attempts = item.max_answer_attempts
        const max_answer_attempts = parseTestInteger(attempts, field)
        const sort_order = order[i]
        return {
            id, question_id, sort_order, points, max_answer_attempts,
            is_required, data
        }
    })
    return {
        id,
        ...fields,
        sort_order,
        selection_mode,
        selection_count,
        order_mode,
        items
    }
}

function getSectionsBody(card, saved) {
    const order = getOrder(card.sections, saved.sections)
    const originals = new Map()
    for (const section of saved.sections) {
        originals.set(section.id, section)
    }
    return card.sections.map((section, index) => {
        const original = originals.get(section.id)
        return getSectionBody(section, original, index, order[index])
    })
}

export function getTestBody(card, saved) {
    const { status, access_mode } = card
    const attempts = getAttemptsBody(card.data.attempts)
    const sections = getSectionsBody(card, saved)
    const version = getTestVersion(card, saved, attempts, sections)
    const fields = getBodyFields(card, saved, '', version)
    if (version === 2) {
        fields.data.attempts = attempts
    } else {
        for (const section of sections) {
            for (const item of section.items) {
                delete item.max_answer_attempts
            }
        }
    }
    const period = card.completion_period_days
    const term = card.result_validity_days
    const completion = parseTestInteger(period, 'completion_period_days')
    const policies = getDeadlinePolicies()
    const needsTimer = completion !== null &&
        card.data.deadline_policy !== policies.hard
    if (needsTimer && fields.time_limit_seconds === null) {
        const message = 'Для выбранной политики времени укажите длительность ' +
            'теста или уберите срок прохождения'
        const error = new RangeError(message)
        error.field = 'time_limit_seconds'
        throw error
    }
    const validity = parseTestInteger(term, 'result_validity_days')
    fields.data.grading_scale = getGradingScaleBody(card.data.grading_scale)
    const body = {
        ...fields,
        status,
        access_mode,
        completion_period_days: completion,
        result_validity_days: validity,
        sections
    }
    if (saved.id) {
        body.revision = saved.revision
    }
    return body
}

// При восстановлении не пропускаем незаконченный ввод через getTestBody.
export function restoreTestState({ saved, draft, questions }) {
    const original = getTestDraft(saved)
    const changed = draft && isTestChanged(original, draft)
    return { saved, original, draft: changed ? draft : null, questions }
}

export function getTestState({ record, keepDraft }, previous) {
    const current = getTestQuestions(record)
    if (keepDraft) {
        // После потерянного POST в черновике могут быть уже другие вопросы.
        const incoming = Object.values(current)
        const questions = mergeTestQuestions(previous.questions, incoming)
        const draft = previous.card
        return restoreTestState({ saved: record, draft, questions })
    }
    return restoreTestState({ saved: record, questions: current })
}
