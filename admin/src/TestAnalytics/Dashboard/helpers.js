import { getCharts } from '../Charts/helpers.js'
import { getOptionPage } from '../Filters/helpers.js'
import { describePeriod } from '../Filters/period.js'
import { formatAmount, getCards, getReading } from '../Metric/helpers.js'

function getMessages(data) {
    const messages = [...data.warnings]
    if (data.future) {
        messages.push('Выбранный период ещё не наступил.')
        return messages
    }

    if (data.previous_period) {
        const previous = { timezone: data.timezone, period: data.previous_period }
        const { range } = describePeriod(previous)
        messages.push('Период сравнения — ' + range)
    }
    const reasons = {
        cancelled: 'Отменены', diagnostic: 'Без оценки успешности',
        invalidated: 'Аннулированы', outside_percent_bounds: 'Вне диапазонов'
    }
    if (data.report === 'summary') {
        for (const item of data.excluded) {
            const reason = reasons[item.reason]
            if (reason) {
                const count = formatAmount(item.count)
                messages.push(reason + ' — ' + count)
            }
        }
    }
    return messages
}

export function getDashboard(data, applied) {
    if (!data) {
        return null
    }
    const cards = getCards(data)
    const charts = getCharts(data)
    const messages = getMessages(data)
    if (!cards.length && !charts.length && !messages.length &&
        data.report !== 'distribution') {
        return null
    }
    if (!charts.some(chart => chart.rows.length)) {
        messages.push('Нет данных для диаграмм.')
    }
    const paged = charts.length && !data.interval &&
        (data.total || applied.offset)
    const page = paged ? getOptionPage(applied, data) : null
    return { cards, charts, messages, page }
}

export function getSelection(row, details) {
    const { query, data, error } = details
    const { metric, name, label, point } = row
    const title = label ? name + ' · ' + label : name
    const parts = {
        records: 'Записи', numerator: 'Числитель', denominator: 'Знаменатель'
    }
    const options = metric.detail_parts.map(part => ({
        label: parts[part], active: query.detail_part === part,
        params: { ...query, detail_part: part }
    }))
    const selection = point?.selection
    const id = selection?.question_id ?? point?.question_id
    const revision = selection?.question_revision ?? point?.question_revision
    const filters = { question_ids: [id], question_revision: revision }
    const distribution = query.report === 'questions' && id ? { filters } : null
    const previous = query.comparison_side === 'previous'
    const comparison_side = previous ? 'current' : 'previous'
    const caption = previous ? 'Текущий период' : 'Прошлый период'
    const comparison = metric.comparison ? { ...query, comparison_side } : null
    const reading = data ? getReading(data.metric) : row
    const value = previous ? reading.previous : reading.value
    const ratio = previous ? '' : reading.ratio
    const total = formatAmount(data?.total)
    const status = data ? 'Записей в выборке — ' + total :
        error?.message ?? 'Загружаем выборку…'
    return {
        title, options, comparison, caption, reading, status, distribution,
        value, ratio
    }
}
