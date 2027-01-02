import { isAssignmentTime, isEarlier } from '../TestAssignments/dates.js'
import { invalid } from '../TestAssignments/validation.js'
import { isTestUUID } from '../Tests/testResponse.js'
import {
    getTestNumberText,
    isTestInteger,
    parseTestJSON,
    positiveInt64
} from '../Tests/numbers.js'

export function getAnalyticsDraft(now = new Date()) {
    const year = now.getFullYear()
    const month = now.getMonth()
    const day = now.getDate()
    const start = new Date(year, month, day - 29)
    const end = new Date(year, month, day + 1)
    const from = start.toISOString()
    const to = end.toISOString()
    const clock = Intl.DateTimeFormat()
    const { timeZone } = clock.resolvedOptions()
    return {
        report: 'summary', interval: 'day', timezone: timeZone,
        filters: {}, period: { basis: 'assigned_at', from, to }
    }
}

export function getDetailParts() {
    return {
        records: 'records', numerator: 'numerator', denominator: 'denominator'
    }
}

export function getAnalyticsReports() {
    const grouped = {
        tests: ['tests'], publications: ['publications'],
        employees: ['employees'], organizations: ['organizations'],
        subdivisions: ['subdivisions'], positions: ['positions']
    }
    return {
        ...grouped, summary: [], dynamics: ['interval'],
        assignments: ['status', 'availability', 'source_type', 'issuance'],
        results: [
            'outcome', 'validity', 'grade', 'max_score',
            'percent_bin', 'duration_bin'
        ],
        attempts: [
            'attempt_number', 'attempt_count', 'finish_reason',
            'percent_bin', 'duration_bin'
        ],
        sections: ['section'], questions: ['question', 'placement'],
        events: ['question', 'placement', 'event_type'], distribution: ['answer']
    }
}

export function isAnalyticsPeriod(period) {
    return isAssignmentTime(period?.from) && isAssignmentTime(period.to) &&
        isEarlier(period.from, period.to)
}

export function analyticsCount(value) {
    return value === 0 ? 0n : positiveInt64(value)
}

function decimal(value, field) {
    if (typeof value !== 'number' && typeof value !== 'string' &&
        typeof value !== 'bigint' && !JSON.isRawJSON(value)) {
        invalid(field, 'Ожидается число.')
    }
    const text = getTestNumberText(value)
    const literal = text.replace(',', '.')
    if (!/^-?(0|[1-9]\d*)(\.\d+)?$/.test(literal)) {
        invalid(field, 'Укажите число без округления.')
    }
    // Числовые границы Go возвращает без знака у нуля.
    if (/^-0(?:\.0{1,6})?$/.test(literal)) {
        return 0
    }
    return parseTestJSON(literal)
}

function positive(value, field) {
    const number = decimal(value, field)
    if (!positiveInt64(number)) {
        invalid(field, 'Укажите положительное целое число.')
    }
    return number
}

function flag(value, field) {
    if (typeof value !== 'boolean') {
        invalid(field, 'Выберите да или нет.')
    }
    return value
}

function text(value, field) {
    if (typeof value !== 'string' || !value.trim()) {
        invalid(field, 'Укажите значение фильтра.')
    }
    return value
}

function list(values, field) {
    if (!Array.isArray(values)) {
        invalid(field, 'Ожидается список значений.')
    }
    const ids = field.endsWith('_ids')
    const unique = new Set()
    for (const value of values) {
        text(value, field)
        if (ids && !isTestUUID(value)) {
            invalid(field, 'Укажите UUID.')
        }
        const normalized = ids ? value.toLowerCase() : value
        unique.add(normalized)
    }
    if (!unique.size || unique.size > 100) {
        invalid(field, 'Выберите от 1 до 100 значений.')
    }
    const result = [...unique]
    return result.sort()
}

function dateRange(value, field) {
    const { from, to } = value ?? {}
    const keys = Object.keys(value ?? {})
    if (keys.some(key => key !== 'from' && key !== 'to') ||
        from === undefined && to === undefined ||
        from !== undefined && !isAssignmentTime(from) ||
        to !== undefined && !isAssignmentTime(to) ||
        from && to && !isEarlier(from, to)) {
        invalid(field, 'Проверьте даты и порядок границ.')
    }
    return { from, to }
}

// Сравнение границ выполняем в целых миллионных долях, включая числа
// за пределами безопасных целых Number. Допустимый масштаб проверяет API.
function units(value, field) {
    const literal = getTestNumberText(value)
    const [whole, fraction = ''] = literal.split('.')
    if (fraction.length > 6) {
        invalid(field, 'Укажите не более шести знаков после запятой.')
    }
    const digits = whole + fraction.padEnd(6, '0')
    return BigInt(digits)
}

function range(value, field) {
    const { min, max } = value ?? {}
    const keys = Object.keys(value ?? {})
    if (keys.some(key => key !== 'min' && key !== 'max') ||
        min === undefined && max === undefined) {
        invalid(field, 'Укажите хотя бы одну границу.')
    }
    const lower = min === undefined ? undefined : decimal(min, field + '.min')
    const upper = max === undefined ? undefined : decimal(max, field + '.max')
    const start = lower === undefined ? 0n : units(lower, field)
    if (start < 0n || upper !== undefined && units(upper, field) < start) {
        invalid(field, 'Проверьте значение и порядок границ.')
    }
    return { min: lower, max: upper }
}

function bounds(values, field) {
    if (!Array.isArray(values) || values.length < 2 || values.length > 51) {
        invalid(field, 'Укажите от 2 до 51 границы.')
    }
    let previous = null
    return values.map(value => {
        const result = decimal(value, field)
        const current = units(result, field)
        if (previous !== null && current <= previous) {
            invalid(field, 'Укажите границы в возрастающем порядке.')
        }
        previous = current
        return result
    })
}

export function getRulesByReport(report, options = false) {
    const reports = getAnalyticsReports()
    if (!Object.hasOwn(reports, report)) {
        invalid('report', 'Неизвестный отчёт.')
    }
    const groups = reports[report]
    const grouped = groups[0] === report
    const questions = report === 'questions'
    const sections = report === 'sections'
    if (options && !grouped && !questions && !sections) {
        invalid('report', 'Справочник недоступен.')
    }

    const filters = {
        test_ids: list, test_version_ids: list, collaborator_ids: list,
        org_ids: list, subdivision_ids: list, position_ids: list, missing: list,
        staff_sources: list, source_types: list, creation_methods: list,
        creation_actions: list, creation_operation_ids: list, issuance: list
    }
    const bases = ['assigned_at', 'event']
    const summary = report === 'summary'
    const dynamics = report === 'dynamics'
    const assignments = report === 'assignments'
    const attempts = report === 'attempts'
    const observations = !summary && !dynamics && !assignments
    if (!grouped && !summary && !dynamics) {
        bases.push('finished_at', assignments ? 'due_at' : 'invalidated_at')
    }
    if (attempts) {
        bases.push('attempt_started_at', 'attempt_finished_at')
    }
    if (options) {
        return { filters, bases }
    }

    if (summary || assignments || grouped) {
        Object.assign(filters, {
            statuses: list, started: flag, active: flag, availability: list,
            available_from: dateRange, open: flag, unfinished: flag,
            overdue_unstarted: flag, after_due: flag, deadline_policies: list
        })
    }
    if (filters.statuses || attempts) {
        Object.assign(filters, { due_at: dateRange, has_due: flag })
    }
    if (!assignments) {
        Object.assign(filters, {
            outcomes: list, validity: text, score: range, percent: range,
            grades: list, duration_seconds: range, attempt_count: range,
            result_policies: list, has_retry: flag, legacy: flag
        })
    }
    if (observations) {
        Object.assign(filters, {
            attempt_number: range, credited: flag, finish_reasons: list,
            question_ids: list, question_revision: positive,
            question_types: list, section_ids: list, item_ids: list,
            correctness: list, skipped: flag, not_opened: flag,
            cleared: flag, time_expired: flag
        })
    }
    if (summary || attempts || report === 'results') {
        filters.percent_bounds = bounds
    }
    if (questions) {
        Object.assign(filters, { difficulty: range, min_sample: positive })
    }
    if (report === 'events') {
        filters.event_types = list
    }
    if (report === 'distribution') {
        filters.numeric_bounds = bounds
    }
    const scope = attempts ? 'all_completed' : 'credited'
    return {
        groups, bases, filters, summary, dynamics,
        scope: observations ? scope : undefined
    }
}

export function prepareFilters(input = {}, rules) {
    if (!input || typeof input !== 'object' || Array.isArray(input)) {
        invalid('filters', 'Проверьте фильтры.')
    }
    const result = {}
    const entries = Object.entries(input)
    for (const [key, value] of entries) {
        const field = 'filters.' + key
        if (!Object.hasOwn(rules.filters, key)) {
            invalid(field, 'Фильтр недоступен для этого отчёта.')
        }
        result[key] = rules.filters[key](value, field)
    }
    if (result.question_revision && result.question_ids?.length !== 1) {
        invalid('filters.question_revision', 'Выберите один вопрос.')
    }
    if (rules.filters.numeric_bounds && !result.question_revision) {
        invalid('filters.question_revision', 'Выберите редакцию вопроса.')
    }
    if (result.min_sample && !isTestInteger(result.min_sample)) {
        invalid('filters.min_sample', 'Проверьте размер выборки.')
    }
    return result
}

// При смене отчёта переносим только допустимые ограничения. Черновик
// проходит тот же отбор отдельно, чтобы правка не применялась при переходе.
export function changeAnalyticsReport(query, report, removed) {
    const rules = getRulesByReport(report)
    const filters = {}
    const entries = Object.entries(query.filters)
    const child = query.report === 'distribution' || query.report === 'events'
    for (const [name, value] of entries) {
        if (name === 'question_types' && report === 'distribution' &&
            value.length > 1) {
            removed.add(name)
            continue
        }
        const revision = name === 'question_ids' || name === 'question_revision'
        if (child && revision && report !== 'distribution') {
            continue
        }
        if (!Object.hasOwn(rules.filters, name)) {
            removed.add(name)
            continue
        }
        if (name === 'missing' && !rules.filters.grades && Array.isArray(value)) {
            const rest = value.filter(item => item !== 'grade')
            if (rest.length !== value.length) {
                removed.add(name)
            }
            if (rest.length) {
                filters[name] = rest
            }
            continue
        }
        filters[name] = value
    }
    const period = { ...query.period }
    if (!rules.bases.includes(period.basis)) {
        period.basis = 'assigned_at'
        removed.add('period.basis')
    }
    const result = { report, filters, period, timezone: query.timezone }
    if (rules.scope) {
        const previous = getRulesByReport(query.report)
        const custom = query.attempt_scope &&
            query.attempt_scope !== previous.scope
        result.attempt_scope = custom ? query.attempt_scope : rules.scope
        if (filters.credited === false) {
            result.attempt_scope = 'all_completed'
        }
    }
    if (rules.summary || rules.dynamics) {
        result.interval = query.interval ?? 'day'
    }
    if (rules.dynamics) {
        result.metric = 'assigned'
    }
    return result
}
