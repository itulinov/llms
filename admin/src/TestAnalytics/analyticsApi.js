import { structureApi } from '../structure-api.js'
import { invalid } from '../TestAssignments/validation.js'
import { parseTestJSON } from '../Tests/numbers.js'
import { checkAnalyticsResponse } from './analyticsResponse.js'
import {
    analyticsCount,
    getDetailParts,
    getRulesByReport,
    isAnalyticsPeriod,
    prepareFilters
} from './helpers.js'

function setPage(body, query, options) {
    const { limit = 50, offset = 0, sort } = query
    if (!Number.isInteger(limit) || limit < 1 || limit > 100) {
        invalid('limit', 'Укажите размер страницы от 1 до 100.')
    }
    const start = typeof offset === 'bigint' ? offset : analyticsCount(offset)
    if (start === null || start < 0n || start > 9223372036854775807n) {
        invalid('offset', 'Проверьте смещение страницы.')
    }
    body.limit = limit
    const literal = String(start)
    body.offset = parseTestJSON(literal)
    if (sort && !options) {
        const { field, direction } = sort
        if (typeof field !== 'string' || !/^[a-z][a-z0-9_]*$/.test(field)) {
            invalid('sort.field', 'Выберите столбец сортировки.')
        }
        if (direction !== 'asc' && direction !== 'desc') {
            invalid('sort.direction', 'Выберите направление сортировки.')
        }
        body.sort = { field, direction }
    }
}

function setReport(body, query, rules, details) {
    if (rules.summary || rules.dynamics) {
        body.interval = query.interval ?? 'day'
    }
    const group = query.group_by ?? rules.groups[0]
    if (!rules.summary && !rules.groups.includes(group)) {
        invalid('group_by', 'Выберите группировку отчёта.')
    }
    if (group && (!rules.summary || details)) {
        body.group_by = group
    }
    if (rules.scope) {
        body.attempt_scope = query.attempt_scope ?? rules.scope
        const credited = body.attempt_scope === 'credited'
        if (credited && body.filters.credited === false) {
            const hint = 'Для незасчитанных попыток выберите все завершённые.'
            invalid('filters.credited', hint)
        }
    }
    if (details || rules.dynamics) {
        if (!query.metric) {
            invalid('metric', 'Выберите показатель.')
        }
        body.metric = query.metric
    }
    if (details) {
        const parts = getDetailParts()
        if (!Object.hasOwn(parts, query.detail_part)) {
            invalid('detail_part', 'Выберите часть показателя.')
        }
        body.detail_part = query.detail_part
        if (query.selection) {
            body.selection = { ...query.selection }
        }
        if (query.comparison_side) {
            body.comparison_side = query.comparison_side
        }
    }
}

export function prepareAnalytics(query, mode = 'report') {
    const options = mode === 'options'
    const details = mode === 'details'
    const { report, period, timezone } = query
    const rules = getRulesByReport(report, options)
    const filters = prepareFilters(query.filters, rules)
    const body = { report, filters }
    if (period || !options) {
        if (!rules.bases.includes(period?.basis)) {
            invalid('period.basis', 'Выберите основание периода.')
        }
        if (!isAnalyticsPeriod(period)) {
            invalid('period.to', 'Укажите корректные границы периода.')
        }
        if (typeof timezone !== 'string' || !timezone.trim()) {
            invalid('timezone', 'Выберите часовой пояс.')
        }
        body.period = { ...period }
        body.timezone = timezone
        if (period.basis === 'invalidated_at' && !options) {
            if (filters.validity && filters.validity !== 'invalidated') {
                const hint = 'По дате аннулирования доступны только ' +
                    'аннулированные результаты.'
                invalid('filters.validity', hint)
            }
            filters.validity ??= 'invalidated'
        }
        if (period.basis === 'due_at' && filters.has_due === false) {
            invalid('filters.has_due', 'Выберите назначения со сроком.')
        }
    }
    if (options) {
        body.q = query.q?.trim() ?? ''
    } else {
        setReport(body, query, rules, details)
    }
    if (!rules.summary || details) {
        setPage(body, query, options)
    }
    return body
}

async function read(query, mode, signal) {
    signal?.throwIfAborted()
    const body = prepareAnalytics(query, mode)
    const summary = mode === 'report' && body.report === 'summary'
    const path = 'test-analytics/' + (summary ? 'summary' : mode)
    const options = { parse: parseTestJSON }
    const data = await structureApi(path, 'POST', body, signal, options)
    signal?.throwIfAborted()
    checkAnalyticsResponse(data, body, mode)
    return data
}

export function readAnalytics(query, signal) {
    return read(query, 'report', signal)
}

export function readAnalyticsDetails(query, signal) {
    return read(query, 'details', signal)
}

export function readAnalyticsOptions(query, signal) {
    return read(query, 'options', signal)
}
