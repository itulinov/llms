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
