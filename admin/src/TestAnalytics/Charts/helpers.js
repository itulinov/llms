import { getStatusLabels } from '../../TestAssignments/AssignmentCard/helpers.js'
import { getOutcomeLabels } from '../../TestResults/helpers.js'
import { getTestNumberText } from '../../Tests/numbers.js'
import { getReportLabels } from '../Filters/fields.js'
import { getMetricLabels } from '../Metric/labels.js'
import { getReading, formatAmount } from '../Metric/helpers.js'

function getColors() {
    return ['#3063b7', '#11806e', '#b86118', '#7055ac', '#62768e']
}

function getColorByGroup(group, selection, line) {
    const colors = getColors()
    if (group === 'status' || group === 'outcome') {
        const indices = {
            assigned: 0, completed: 1, expired: 2, in_progress: 3, cancelled: 4,
            diagnostic: 0, passed: 1, failed: 2
        }
        const index = indices[selection.value] ?? 0
        return colors[index]
    }

    return colors[line]
}

export function getPointLabel(group, point) {
    const { label, selection, version } = point
    if (group === 'status' || group === 'outcome') {
        const names = group === 'status' ? getStatusLabels() : getOutcomeLabels()
        return names[selection.value] ?? label
    }

    if (group === 'interval') {
        const [year, month, day] = label.split('-')
        return day ? day + '.' + month + '.' + year : label
    }

    if (group === 'answer' && selection.left_id) {
        return label + ' → ' + point.right_label
    }

    if (group === 'answer' && selection.id && selection.number) {
        return label + ' · Позиция ' + selection.number
    }

    if (group === 'attempt_number' && selection.number) {
        return 'Попытка ' + selection.number
    }

    const parts = [label]
    const revision = selection.question_revision ?? point.question_revision
    if (revision) {
        const number = getTestNumberText(revision)
        parts.push('Ред. ' + number)
    }
    if (version) {
        parts.push('Версия ' + version)
    }
    if (point.section_name) {
        parts.push(point.section_name)
    }
    return parts.join(' · ')
}

function describePoint(row, labels) {
    const { point, ratio, basis, metric, sample } = row
    const notes = [ratio, basis]
    if (point.future) {
        notes.push('Будущий интервал')
    } else {
        notes.push('В выборке ' + sample)
    }
    if (point.partial) {
        notes.push('Неполный интервал')
    }
    if (point.small_sample) {
        notes.push('Малая выборка')
    }
    if (point.incomplete) {
        notes.push('Неполные данные')
    }
    if (metric.cumulative != null) {
        const cumulative = formatAmount(metric.cumulative, metric.unit)
        notes.push('Накоплено ' + cumulative)
    }
    if (row.change) {
        notes.push('Изменение ' + row.change)
    }
    const others = [
        'results', 'participants', 'passed', 'percent_rate',
        'duration_rate', 'choice_rate', 'bin_rate', 'average_position'
    ]
    for (const item of point.metrics) {
        if (item !== metric && others.includes(item.id)) {
            const extra = getReading(item, null, null, labels)
            notes.push(extra.name + ' — ' + extra.value)
        }
    }
    const filled = notes.filter(Boolean)
    return filled.join(' · ')
}

function getRows(series, line = 0) {
    const { points, group_by, metric } = series
    const rows = []
    const labels = getMetricLabels()
    for (const [index, point] of points.entries()) {
        const item = point.metrics.find(entry => entry.id === metric)
        if (!item) {
            continue
        }
        const reading = getReading(item, group_by, point.selection, labels)
        const label = getPointLabel(group_by, point)
        const key = line + '-' + index
        const color = getColorByGroup(group_by, point.selection, line)
        const raw = getTestNumberText(item.value)
        const number = item.value == null ? null : Number(raw)
        const row = { ...reading, key, point, label, color, number, index, line }
        row.description = describePoint(row, labels)
        const amount = row.name + ' — ' + row.value
        row.hint = amount + ' · ' + label + ' · ' + row.description
        rows.push(row)
    }
    return rows
}

function getTrend(id, title, series) {
    const rows = series.flatMap(getRows)
    const legend = []
    for (const index of series.keys()) {
        const row = rows.find(entry => entry.line === index)
        if (row) {
            const { name, color } = row
            legend.push({ name, color, index })
        }
    }
    return { id, title, kind: 'line', rows, legend }
}

function getCategory(series) {
    const { group_by: id, metric } = series
    const rows = getRows(series)
    const names = getReportLabels()
    const titles = {
        status: 'Назначения по статусам', outcome: 'Итоги тестирования',
        percent_bin: 'Распределение процентов',
        duration_bin: 'Распределение продолжительности',
        attempt_number: 'Успешность по номеру попытки',
        question: 'Сложность вопросов', placement: 'Сложность по размещениям'
    }
    const types = {
        status: 'stack', outcome: 'stack', percent_bin: 'columns',
        duration_bin: 'columns', attempt_number: 'columns'
    }
    const kind = types[id] ?? 'bars'
    const indicator = metric === 'results' ? 'Число результатов' : 'Успешность'
    const title = titles[id] ?? names[id] + ' · ' + indicator
    return { id, kind, title, rows }
}

function summaryCharts(series) {
    const charts = []
    const categories = [
        'status', 'outcome', 'percent_bin', 'duration_bin', 'tests',
        'publications', 'organizations', 'subdivisions', 'attempt_number'
    ]
    const events = ['assigned', 'launches', 'completed']
    const timeline = series.filter(item => item.group_by === 'interval')
    const counts = timeline.filter(item => events.includes(item.metric))
    const rates = timeline.filter(item => item.metric === 'passed_rate')
    const title = 'Назначения, запуски и завершения'
    const activity = getTrend('activity', title, counts)
    charts.push(activity)
    if (rates.length) {
        const success = getTrend('success', 'Динамика успешности', rates)
        charts.push(success)
    }
    for (const id of categories) {
        const line = series.find(item => item.group_by === id)
        if (line) {
            const chart = getCategory(line)
            if (line.points.some(point => point.selection.other)) {
                chart.report = id === 'attempt_number' ? 'attempts' : id
            }
            charts.push(chart)
        }
    }
    return charts
}

function answerCharts(items) {
    const charts = []
    const group_by = 'answer'
    const choices = getRows({ group_by, points: items, metric: 'choices' })
    const bins = getRows({ group_by, points: items, metric: 'bin_count' })
    if (choices.length) {
        const { left_id, number } = choices[0].point.selection
        const kind = left_id || number ? 'matrix' : 'bars'
        const title = left_id ? 'Соответствия' :
            number ? 'Позиции элементов' : 'Выбор вариантов'
        charts.push({ id: 'choices', kind, title, rows: choices })
    }
    if (bins.length) {
        const title = 'Распределение ответов'
        charts.push({ id: 'bins', kind: 'columns', title, rows: bins })
    }
    return charts
}

export function getCharts(data) {
    const { report, series, group_by, items } = data
    if (report === 'summary') {
        return summaryCharts(series)
    }

    if (report === 'dynamics') {
        const trend = getTrend('dynamics', 'Динамика', series)
        return [trend]
    }

    if (report === 'distribution') {
        return answerCharts(items)
    }

    if (report === 'questions') {
        const available = data.totals.some(item => item.id === 'difficulty')
        if (!available) {
            return []
        }
        const metric = 'difficulty'
        const chart = getCategory({ group_by, points: items, metric })
        chart.sortable = true
        return [chart]
    }

    const groups = ['tests', 'publications', 'organizations', 'subdivisions']
    if (groups.includes(group_by) || group_by === 'attempt_number') {
        const rate = data.totals.some(item => item.id === 'passed_rate')
        if (!rate && group_by === 'attempt_number') {
            return []
        }
        const metric = rate ? 'passed_rate' : 'results'
        const chart = getCategory({ group_by, points: items, metric })
        return [chart]
    }

    return []
}
