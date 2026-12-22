import { newAnswerId as newUUID } from '../Questions/answers.js'
import { parseSelectionCount } from './sections.js'
import {
    formatTestMinutes,
    parseTestInteger,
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

export function newTestSection(name = 'Основной') {
    const id = newUUID()
    return {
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
            schema_version: 1,
            instructions: '',
            navigation: { mode: null, allow_back: null, allow_skip: null }
        },
        items: []
    }
}

export function newTest() {
    const createKey = newUUID()
    const main = newTestSection()
    const policies = getDeadlinePolicies()
    return {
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
            schema_version: 1,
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
                default_points: item.default_points
            }
        }
    }
    return questions
}

function getDraftFields(row) {
    const percent = String(row.passing_percent ?? '')
    const minutes = formatTestMinutes(row.time_limit_seconds)
    const data = structuredClone(row.data)
    return {
        name: row.name,
        code: row.code ?? '',
        passing_percent: percent,
        time_limit_minutes: minutes,
        data
    }
}

function getItemDraft(item) {
    const { id, question_id, is_required } = item
    const points = String(item.points ?? '')
    const data = structuredClone(item.data)
    return { id, question_id, is_required, points, data }
}

export function getSectionDraft(section) {
    const { id, selection_mode, order_mode } = section
    const fields = getDraftFields(section)
    const selection_count = String(section.selection_count ?? '')
    const items = section.items.map(getItemDraft)
    return { id, ...fields, selection_mode, selection_count, order_mode, items }
}

export function getTestDraft(record) {
    const { status, access_mode } = record
    const fields = getDraftFields(record)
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

export function isTestChanged(original, card) {
    const keys = Object.keys(original)
    for (const key of keys) {
        if (original[key] === card[key]) {
            continue
        }
        if (key !== 'data' && key !== 'sections') {
            return true
        }
        if (JSON.stringify(original[key]) !== JSON.stringify(card[key])) {
            return true
        }
    }
    return false
}

function getBodyFields(row, saved, prefix) {
    const threshold = prefix + 'passing_percent'
    const percent = parseTestPercent(row.passing_percent, threshold)
    const field = prefix + 'time_limit_seconds'
    const seconds = saved?.time_limit_seconds
    const duration = parseTestMinutes(row.time_limit_minutes, field, seconds)
    return {
        name: row.name,
        code: row.code || (saved?.code === '' ? '' : null),
        passing_percent: percent,
        time_limit_seconds: duration
    }
}

// В черновике порядок задаёт массив. Если состав и порядок прежние,
// не меняем разреженные номера строк, полученные с сервера.
function getOrder(rows, saved) {
    const same = rows.length === saved?.length &&
        rows.every((row, i) => row.id === saved[i].id)
    return rows.map((row, i) => same ? saved[i].sort_order : i + 1)
}

function getSectionBody(section, saved, index, sort_order) {
    const { id, selection_mode, order_mode, data } = section
    const prefix = 'sections[' + index + '].'
    const fields = getBodyFields(section, saved, prefix)
    const field = prefix + 'selection_count'
    const selection_count = parseSelectionCount(section, field)
    const order = getOrder(section.items, saved?.items)
    const items = section.items.map((item, i) => {
        const { id, question_id, is_required, data } = item
        const path = prefix + 'items[' + i + '].points'
        const points = parseTestPoints(item.points, path)
        const sort_order = order[i]
        return { id, question_id, sort_order, points, is_required, data }
    })
    return {
        id,
        ...fields,
        sort_order,
        selection_mode,
        selection_count,
        order_mode,
        data,
        items
    }
}

function getBoundaryBody(boundary, index) {
    const field = 'data.grading_scale.boundaries[' + index + '].percent'
    const percent = parseTestPercent(boundary.percent, field)
    if (percent === null) {
        const error = new RangeError('Укажите процент границы шкалы')
        error.field = field
        throw error
    }
    return { percent, grade: boundary.grade }
}

export function getTestBody(card, saved) {
    const { status, access_mode } = card
    const fields = getBodyFields(card, saved, '')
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
    const scale = card.data.grading_scale
    const boundaries = scale.boundaries.map(getBoundaryBody)
    const grading_scale = { enabled: scale.enabled, boundaries }
    const data = { ...card.data, grading_scale }
    const order = getOrder(card.sections, saved.sections)
    const originals = new Map()
    for (const section of saved.sections) {
        originals.set(section.id, section)
    }
    const sections = card.sections.map((section, index) => {
        const original = originals.get(section.id)
        return getSectionBody(section, original, index, order[index])
    })
    const body = {
        ...fields,
        status,
        access_mode,
        completion_period_days: completion,
        result_validity_days: validity,
        data,
        sections
    }
    if (saved.id) {
        body.revision = saved.revision
    }
    return body
}

export function getTestState({ record, keepDraft }, previous) {
    const original = getTestDraft(record)
    const current = getTestQuestions(record)
    if (keepDraft) {
        // После потерянного POST в черновике могут быть уже другие вопросы.
        const questions = { ...previous.questions, ...current }
        return { saved: record, original, draft: previous.card, questions }
    }
    return { saved: record, original, draft: null, questions: current }
}
