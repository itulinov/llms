import { getTestNumberText } from '../../Tests/numbers.js'
import { getStaffLabels } from '../Filters/fields.js'
import { formatAmount } from '../Metric/helpers.js'
import { displayInstant, getReportClock } from '../Periods/helpers.js'

export function getMemberMetric(query) {
    if (query.metric === 'participant_rate') {
        return query.detail_part === 'numerator' ? 'results' : 'assigned'
    }

    const ids = {
        participants: 'results', results_per_participant: 'results',
        passed_participants: 'passed', recipients: 'assigned',
        completed_recipients: 'completed', open_recipients: 'open',
        overdue_recipients: 'overdue_unstarted'
    }
    return ids[query.metric]
}

export function getMemberQuery(request, id) {
    const { data, query } = request
    const metric = getMemberMetric(query)
    if (!metric || !data?.items.some(row => row.collaborator_id === id)) {
        return null
    }
    const filters = { ...query.filters, collaborator_ids: [id] }
    if (query.metric === 'participant_rate' && metric === 'assigned') {
        const statuses = filters.statuses ?? [
            'assigned', 'in_progress', 'completed', 'expired'
        ]
        filters.statuses = statuses.filter(status => status !== 'cancelled')
    }
    const detail = {
        ...query, filters, metric, detail_part: 'records', offset: 0,
        sort: undefined
    }
    // В ряду динамики нет метрики results. Берём итог сводки ровно за
    // выбранный сервером интервал, включая границы предыдущего периода.
    if (query.group_by === 'interval' || query.report === 'dynamics') {
        const previous = query.comparison_side === 'previous'
        const current = data.selection ?? query.period
        const range = previous ? data.previous_period : current
        if (!range) {
            return null
        }
        const { from, to } = range
        const period = { basis: query.period.basis, from, to }
        return {
            ...detail, report: 'summary', period, selection: undefined,
            group_by: undefined, comparison_side: undefined
        }
    }
    return detail
}

function getStepByRecord(row, sequence) {
    if (sequence) {
        return 'Событие №' + sequence
    }

    if (row.item_id) {
        return 'Вопрос №' + row.position
    }

    if (row.section_id) {
        return 'Раздел'
    }

    return 'Попытка №' + row.attempt_number
}

function getLinksByRecord(row, query, sequence) {
    const assignment = {
        entity: 'test-assignments', id: row.assignment_id, label: 'Назначение'
    }
    const related = [
        { entity: 'collaborators', id: row.collaborator_id, label: 'Сотрудник' },
        { entity: 'tests', id: row.test_id, label: 'Тест' }
    ]
    if (!row.result_id) {
        return [assignment, ...related]
    }

    const result = {
        entity: 'test-results', id: row.result_id, label: 'Результат'
    }
    const results = [
        'results', 'passed', 'passed_rate', 'average_duration',
        'average_percent', 'invalidated'
    ]
    const summary = query.report === 'results' || results.includes(query.metric)
    if (!row.attempt_id) {
        return summary ? [result, assignment, ...related] :
            [assignment, result, ...related]
    }

    const label = getStepByRecord(row, sequence)
    const direct = { ...result, label, initialResult: row }
    const attempt = query.report === 'attempts' ||
        query.group_by === 'attempt_number'
    if (row.section_id || attempt || !summary) {
        return [direct, result, assignment, ...related]
    }

    return [result, direct, assignment, ...related]
}

export function getDetailRow(row, query) {
    const sequence = getTestNumberText(row.sequence_number)
    const links = getLinksByRecord(row, query, sequence)
    const member = getMemberMetric(query) !== undefined
    const source = getStaffLabels()
    const labels = [row.staff_label, source[row.staff_source]]
    if (row.attempt_number) {
        labels.push('Попытка №' + row.attempt_number)
    }
    if (row.item_id) {
        labels.push('Вопрос №' + row.position)
    }
    if (sequence) {
        labels.push('Событие №' + sequence)
    }
    if (row.section_id && !row.item_id) {
        labels.push('Раздел ' + row.section_id)
    }
    if (row.operation_id) {
        labels.push('Операция ' + row.operation_id)
    }
    const text = labels.filter(Boolean)
    const description = text.join(' · ')
    const value = formatAmount(row.value)
    const recipient = row.collaborator_id
    const id = member ? recipient : row.assignment_id
    const parts = [id, row.attempt_id, row.section_id, row.item_id, sequence]
    const key = parts.join('/')
    return { id, key, links, description, value, recipient, member }
}

export function getDetailSummary(data) {
    const { metric, timezone, server_time } = data
    const clock = getReportClock(timezone)
    const stamp = displayInstant(clock, server_time)
    const generated = 'Сформировано ' + stamp + ' · ' + timezone
    const parts = []
    if (metric.sum != null) {
        const sum = formatAmount(metric.sum, metric.unit)
        parts.push('Сумма — ' + sum)
    }
    if (metric.id === 'weighted_percent') {
        const earned = formatAmount(metric.numerator, 'points')
        const possible = formatAmount(metric.denominator, 'points')
        parts.push('Набрано — ' + earned, 'Возможно — ' + possible)
    }
    const note = parts.join(' · ')
    return { generated, note }
}

export function hasMetricChanged(before, after) {
    if (!before || !after || before.id !== after.id) {
        return false
    }
    const fields = ['value', 'sample_size', 'numerator', 'denominator']
    for (const field of fields) {
        const value = getTestNumberText(before[field])
        if (value !== getTestNumberText(after[field])) {
            return true
        }
    }
    const previous = getTestNumberText(before.comparison?.previous)
    return previous !== getTestNumberText(after.comparison?.previous)
}

export function getDetailOrder(query) {
    const ascending = [
        'median_percent', 'median_duration', 'p90_duration', 'median_value'
    ]
    const sorted = query.sort ?? (ascending.includes(query.metric) ?
        { direction: 'asc' } : null)
    const up = sorted?.direction === 'asc'
    const direction = up ? 'desc' : 'asc'
    const aria = up ? 'ascending' : 'descending'
    const arrow = up ? ' ↑' : ' ↓'
    const next = { field: 'value', direction }
    return { next, aria: sorted ? aria : undefined, arrow: sorted ? arrow : '' }
}
