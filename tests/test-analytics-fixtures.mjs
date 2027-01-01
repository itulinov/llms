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
