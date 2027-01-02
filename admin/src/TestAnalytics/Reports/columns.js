import { getDistributionColumns } from '../Distribution/helpers.js'
import { getGroupLabels } from '../Filters/fields.js'
import { getMetricGroups, getMetricLabels } from '../Metric/labels.js'
import { getPeriodColumns } from '../Periods/helpers.js'

function getMainByReport(report) {
    const sets = {
        assignments: [
            'assigned', 'recipients', 'started', 'completed', 'completed_rate',
            'unfinished', 'overdue_unstarted', 'cancelled'
        ],
        results: [
            'results', 'participants', 'passed', 'failed', 'diagnostic',
            'passed_rate', 'average_percent', 'average_duration'
        ],
        publications: [
            'assigned', 'results', 'passed_rate', 'average_percent',
            'average_duration', 'results_change', 'passed_rate_change',
            'average_percent_change', 'average_duration_change'
        ],
        attempts: [
            'launches', 'completed_attempts', 'retries', 'attempt_count',
            'credited', 'passed_rate', 'average_percent', 'average_change'
        ],
        sections: [
            'sections', 'opened', 'issued', 'answered', 'answered_rate',
            'passed_rate', 'average_percent', 'average_duration'
        ],
        questions: [
            'issued', 'answered', 'sample_size', 'difficulty', 'correct',
            'incorrect', 'ungraded', 'skipped', 'average_answer_duration'
        ],
        events: [
            'submitted', 'cleared', 'legacy', 'with_repeats', 'repeat_rate',
            'first_correct_rate', 'corrected', 'corrected_rate'
        ]
    }
    return sets[report] ?? [
        'assigned', 'recipients', 'completed', 'completed_rate', 'results',
        'participants', 'participant_rate', 'passed_rate', 'average_percent'
    ]
}

function getModes(data) {
    const { report, items, totals } = data
    if (report === 'distribution') {
        const ids = getDistributionColumns(data)
        return { Ответы: ids }
    }

    const available = new Set()
    for (const row of [{ metrics: totals }, ...items]) {
        for (const metric of row.metrics) {
            available.add(metric.id)
        }
    }
    const main = getMainByReport(report)
    const preferred = [
        'percent_count', 'percent_rate', 'duration_count', 'duration_rate',
        'grade_rate', 'finish_reason_rate', ...main
    ]
    const first = preferred.filter(id => available.has(id))
    if (!first.length || available.size === first.length) {
        return { Основные: [...available] }
    }
    const modes = { Основные: first }
    const groups = getMetricGroups()
    for (const [title, fields] of Object.entries(groups)) {
        const keys = Object.keys(fields)
        const visible = keys.filter(id => available.has(id))
        if (visible.length > 1) {
            modes[title] = visible
        }
    }
    modes['Все показатели'] = [...available]
    return modes
}

function getHeading(data) {
    const { report, group_by } = data
    const groups = getGroupLabels()
    const titles = {
        tests: 'Тест', publications: 'Тест и условия зачёта',
        employees: 'Сотрудник', organizations: 'Организация',
        subdivisions: 'Подразделение', positions: 'Должность',
        section: 'Раздел', interval: 'Интервал', answer: 'Ответ'
    }
    const label = titles[group_by] ?? groups[group_by]
    if (group_by === 'interval') {
        return { id: 'group', label, field: 'from' }
    }

    const named = [
        'tests', 'publications', 'employees', 'positions', 'organizations',
        'subdivisions', 'sections', 'questions'
    ]
    const field = named.includes(report) ? 'name' : group_by
    return { id: 'group', label, field }
}

function describeSort(column, sort) {
    const { field } = column
    if (!field) {
        return column
    }
    const current = sort?.field === field
    const descending = current && sort.direction === 'desc'
    const reverse = current ? !descending : column.metric
    const direction = reverse ? 'desc' : 'asc'
    const order = descending ? 'descending' : 'ascending'
    const icon = descending ? ' ↓' : ' ↑'
    const arrow = current ? icon : ' ↕'
    const aria = current ? order : undefined
    const next = { field, direction }
    return { ...column, arrow, aria, next }
}

export function getColumns(data, sort, mode) {
    const modes = getModes(data)
    const titles = Object.keys(modes)
    const selected = Object.hasOwn(modes, mode) ? mode : titles[0]
    const labels = getMetricLabels(data.report)
    const heading = getHeading(data)
    const columns = [heading]
    if (data.report === 'publications') {
        columns.push(
            { id: 'version', field: 'version', label: 'Версия' },
            { id: 'published_at', field: 'published_at', label: 'Дата выпуска' }
        )
    }
    for (const id of modes[selected]) {
        // При совпадении имён сервер сортирует по ключу группы.
        const field = id === data.group_by ? undefined : id
        columns.push({ id, label: labels[id] ?? id, metric: true, field })
    }
    if (data.report === 'dynamics') {
        const extra = getPeriodColumns(data.totals[0])
        for (const [id, label] of extra) {
            columns.push({ id, label })
        }
    }
    const headers = columns.map(column => describeSort(column, sort))
    const options = {}
    for (const title of titles) {
        options[title] = title
    }
    const choice = {
        name: 'columns', label: 'Столбцы', value: selected, labels: options
    }
    const selector = titles.length > 1 ? choice : null
    return { headers, labels, selector }
}
