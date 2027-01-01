import { getTestNumberText } from '../../Tests/numbers.js'
import { getReading } from '../Metric/helpers.js'
import {
    displayInstant,
    getPeriodCells,
    getReportClock
} from '../Periods/helpers.js'
import { getColumns } from './columns.js'
import { getRowContext, getTitleByGroup } from './groups.js'

function getExtras(context, point, metrics) {
    const { report, clock } = context
    if (report === 'dynamics') {
        return getPeriodCells(clock, point, metrics[0])
    }

    if (report === 'publications' && point.version) {
        const published_at = displayInstant(clock, point.published_at)
        return { version: point.version, published_at }
    }

    return {}
}

function getRow(context, point, headers) {
    const { group, labels, report } = context
    const total = !point.selection
    const key = total ? 'total' : JSON.stringify(point.selection)
    const title = total ? { label: 'Итого по всей выборке' } :
        getTitleByGroup(point, context)
    const { label } = title
    const notes = [title.note]
    if (point.incomplete) {
        notes.push('Неполные данные')
    }
    const messages = notes.filter(Boolean)
    const note = messages.join(' · ')
    const values = {}
    const readings = point.metrics.map(metric => {
        const reading = getReading(metric, group, point.selection, labels)
        values[metric.id] = reading
        return { ...reading, label, point }
    })
    const extra = getExtras(context, point, readings)
    const cells = []
    if (total && report === 'distribution') {
        const parts = readings.map(item => item.name + ' — ' + item.value)
        const value = parts.join(' · ')
        cells.push({ id: 'summary', span: headers.length - 1, value })
    } else {
        for (const { id } of headers.slice(1)) {
            const reading = values[id]
            const value = reading?.value ?? extra[id] ?? '—'
            const ratio = reading?.ratio
            cells.push({ id, value, ratio })
        }
    }
    return { key, label, note, cells, readings, point, total }
}

function getScopeByReport(data) {
    const { report, attempt_scope } = data
    if (report === 'attempts') {
        const selection = attempt_scope === 'credited'
            ? 'только засчитанные попытки' : 'все завершённые попытки'
        return 'Запуски включают отменённые назначения. Для баллов и ' +
            'успешности учтены ' + selection + ' итоговых результатов.'
    }

    if (report === 'dynamics') {
        return 'Время в зоне ' + data.timezone +
            '. Конец интервала не включён. График сохраняет порядок дат.'
    }

    if (report === 'distribution') {
        return 'Доли рассчитаны среди распознанных ответов одной редакции.'
    }

    return ''
}

export function getTable(data, applied, mode) {
    if (!data || data.report === 'summary') {
        return null
    }
    const { headers, selector, labels } = getColumns(data, applied.sort, mode)
    const clock = getReportClock(data.timezone)
    const context = getRowContext(data, clock, labels)
    const rows = data.items.map(point => getRow(context, point, headers))
    const overall = {
        metrics: data.totals, previous_period: data.previous_period
    }
    const total = getRow(context, overall, headers)
    const offset = getTestNumberText(applied.offset ?? 0)
    const missing = !rows.length && offset !== '0'
    const request = { data, offset }
    const scope = getScopeByReport(data)
    const field = applied.sort?.field
    const column = headers.find(header => header.field === field)
    const sorted = column?.label ?? labels[field] ?? field
    const order = applied.sort?.direction === 'desc' ? 'убыванию' : 'возрастанию'
    const sort = field ? sorted + ' по ' + order : ''
    return { rows, total, headers, selector, request, missing, scope, sort }
}

export function getCurrentRow(table, key) {
    if (table && key === table.total.key) {
        return table.total
    }
    return table?.rows.find(row => row.key === key)
}

export function handleRowKey(event, open) {
    if (event.target !== event.currentTarget) {
        return
    }
    if (event.key === 'Enter') {
        event.preventDefault()
        open()
    }
}
