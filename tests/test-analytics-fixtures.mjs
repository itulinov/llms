import { openAdminCard } from './admin-card-helpers.mjs'
import { useTestAnalytics } from '../admin/src/TestAnalytics/useTestAnalytics.js'

export const testId = 'aecf0001-efbe-41f3-842d-000000000001'
export const questionId = 'abcf0002-efbe-41f3-842d-000000000002'

export function periodQuery(report = 'results') {
    return {
        report,
        period: {
            basis: 'assigned_at',
            from: '2026-12-01T00:00:00.000001Z',
            to: '2026-12-31T00:00:00.000002Z'
        },
        timezone: 'Europe/Moscow'
    }
}

export function metric(id, value = 1) {
    return {
        id, value, unit: 'count', basis: 'assigned_at',
        sample_size: 1, excluded: 0, detail_parts: ['records']
    }
}

export function group(selection, item) {
    return { label: 'Группа', selection, metrics: [item] }
}

export function analyticsPage(query, fields = {}) {
    const {
        report, period, timezone, filters = {}, interval, group_by,
        attempt_scope, selection, detail_part, comparison_side
    } = query
    const count = metric('results')
    return {
        report, period, timezone, filters, interval, group_by, attempt_scope,
        selection, detail_part, comparison_side,
        server_time: '2026-12-31T00:00:00.123456Z',
        warnings: [], excluded: [], items: [], total: 0,
        totals: [count], ...fields
    }
}

export function overview(query, value = 1) {
    const item = metric('assigned', value)
    const { from, to } = query.period
    const point = group({ from, to }, item)
    const series = [{ group_by: 'interval', metric: 'assigned', points: [point] }]
    return analyticsPage(query, { series, totals: [item], observed_to: to })
}

export function response(data, status = 200) {
    const body = JSON.stringify(data)
    return new Response(body, { status })
}

export async function mountAnalytics(t, enabled = true) {
    const useModel = props => {
        const options = { ...props, enabled: props.initialId }
        return useTestAnalytics(options)
    }
    const pending = Promise.withResolvers()
    const params = {
        admin: 'first', initialId: enabled, first: pending.promise, useModel
    }
    const shell = await openAdminCard(t, params)
    return {
        ...shell, pending,
        get model() {
            return shell.card()
        },
        get body() {
            const request = shell.calls.at(-1)
            return JSON.parse(request.body)
        }
    }
}

export function rate(id, value, numerator, denominator) {
    return {
        ...metric(id, value), unit: 'percent', sample_size: denominator,
        numerator, denominator, detail_parts: ['numerator', 'denominator']
    }
}

export function dashboard(query) {
    const data = overview(query, 10)
    const assigned = data.totals[0]
    const passed = rate('passed_rate', 20, 2, 10)
    passed.basis = 'finished_at'
    passed.excluded = 1
    passed.comparison = {
        previous: 50, absolute: -30, percentage_points: -30, relative: -60
    }
    const results = metric('results', 11)
    const bin = metric('percent_count', 0)
    const status = group({ value: 'assigned' }, assigned)
    const bucket = group({ bin: 0 }, bin)
    bucket.label = '[0, 10) %'
    const published = group({ id: testId }, passed)
    published.version = 3
    published.label = 'Меры длины'
    const rest = group({ other: true }, passed)
    rest.label = 'Остальные'
    rest.metrics.push(results)
    const missing = group({ missing: true }, results)
    missing.label = 'Нет данных'
    const publications = [published, rest]
    data.totals.push(results, passed)
    data.series.push(
        { group_by: 'status', metric: 'assigned', points: [status] },
        { group_by: 'percent_bin', metric: bin.id, points: [bucket] },
        { group_by: 'publications', metric: passed.id, points: publications },
        { group_by: 'organizations', metric: results.id, points: [missing] }
    )
    return data
}

export function tablePage(query, metrics, selection, fields = {}) {
    const item = group(selection, metrics[0])
    Object.assign(item, fields, { metrics })
    return analyticsPage(query, { items: [item], total: 1, totals: metrics })
}

export function publicationPage(query) {
    const results = metric('results', 8)
    const subjects = metric('participants', 5)
    const score = rate('passed_rate', 75, 6, 8)
    const delta = metric('passed_rate_change', 2.75)
    delta.unit = 'percentage_points'
    const elapsed = metric('average_duration_change', null)
    elapsed.unit = 'seconds'
    const values = [results, subjects, score, delta, elapsed]
    const row = {
        label: 'Меры длины', version: 5, previous_version: 3,
        test_id: questionId, test_code: 'Д-42',
        published_at: '2026-12-12T22:34:00.123456Z',
        result_policy: 'best', passing_mode: 'points',
        min_possible_score: 7.1234, max_possible_score: 12,
        limited_comparability: true
    }
    const data = tablePage(query, values, { id: testId }, row)
    data.totals = [metric('results', 29), metric('participants', 7)]
    return data
}

export function distributionPage(query, type, selection) {
    const labels = {
        multiple_choice: 'Единица', multiple_response: '3',
        match_item: 'Левая', order: 'Событие',
        gap_fill: '11–30', numerical_fill_in_blank: '[-12.000001, 0)'
    }
    const bin = selection.bin != null ||
        selection.number != null && !selection.id
    const amount = metric(bin ? 'bin_count' : 'choices', 2)
    const ratio = rate(bin ? 'bin_rate' : 'choice_rate', 50, 2, 4)
    const values = [amount, ratio]
    if (type === 'order') {
        values.push({ ...metric('average_position', 1.75), unit: 'position' })
    }
    const fields = { label: labels[type], question_type: type }
    if (type === 'match_item') {
        fields.right_label = 'Правая'
    }
    const data = tablePage(query, values, selection, fields)
    data.totals = [metric('answered', 4), metric('skipped', 1)]
    if (type === 'numerical_fill_in_blank') {
        const value = JSON.rawJSON('9007199254740993.000001')
        data.totals.push({ ...metric('max_value', value), unit: 'number' })
    }
    if (type === 'gap_fill') {
        data.totals.push(metric('correct', 3), metric('incorrect', 1))
    }
    return data
}
