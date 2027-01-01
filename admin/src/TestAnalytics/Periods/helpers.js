import { formatAmount } from '../Metric/helpers.js'

export function getReportClock(timeZone) {
    return new Intl.DateTimeFormat('ru-RU', {
        timeZone, year: 'numeric', month: '2-digit', day: '2-digit',
        hour: '2-digit', minute: '2-digit', second: '2-digit'
    })
}

export function displayInstant(clock, value) {
    if (!value) {
        return 'Нет данных'
    }
    const time = new Date(value)
    const fraction = value.match(/\.(\d+)/)
    const suffix = fraction ? ',' + fraction[1] : ''
    return clock.format(time) + suffix
}

function boundaries(clock, period) {
    if (!period) {
        return 'Нет данных'
    }
    const start = displayInstant(clock, period.from)
    const end = displayInstant(clock, period.to)
    return '[' + start + ' — ' + end + ')'
}

export function getPeriodCells(clock, point, reading) {
    const { metric, previous, change } = reading
    const { comparison, cumulative, unit } = metric
    const relative = formatAmount(comparison?.relative, 'percent')
    const accumulated = formatAmount(cumulative, unit)
    const comparisonPeriod = boundaries(clock, point.previous_period)
    return {
        previous, relative, accumulated, comparisonPeriod,
        difference: change || 'Нет данных'
    }
}

export function getPeriodTitle(point, clock) {
    const label = boundaries(clock, point.selection)
    if (point.future) {
        return { label, note: 'Будущий интервал' }
    }

    const note = point.partial ? 'Неполный интервал' : ''
    return { label, note }
}

export function getPeriodColumns(metric) {
    const columns = [
        ['previous', 'Ранее'], ['difference', 'Изменение'],
        ['relative', 'Относительное изменение']
    ]
    if (metric.unit === 'count') {
        columns.push(['accumulated', 'Накоплено'])
    }
    columns.push(['comparisonPeriod', 'Период сравнения'])
    return columns
}
