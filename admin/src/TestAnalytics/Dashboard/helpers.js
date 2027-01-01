import { getCharts } from '../Charts/helpers.js'
import { describePeriod } from '../Filters/period.js'
import { formatAmount, getCards, getReading } from '../Metric/helpers.js'

function getMessages(data) {
    const warnings = new Set(data.warnings)
    const messages = [...warnings]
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
        invalidated: 'Аннулированы', outside_percent_bounds: 'Вне диапазонов',
        unknown_issuance: 'Неизвестная история выдачи',
        no_deadline: 'Без срока', future_deadline: 'Срок ещё не наступил',
        not_opened: 'Не открыты', ungraded: 'Без оценки',
        skipped: 'Пропуски', missing_score: 'Баллы неизвестны',
        missing_answer_time: 'Неизвестно время ответа',
        legacy_missing_sections: 'Попытки без итогов разделов до переноса',
        legacy_unrecognized_answer: 'Не распознаны ответы до переноса',
        legacy_incomplete_history: 'Выдачи с неполной историей до переноса'
    }
    for (const item of data.excluded) {
        const reason = reasons[item.reason] ?? item.reason
        const count = formatAmount(item.count)
        messages.push(reason + ' — ' + count)
    }
    return messages
}

export function getDashboard(data) {
    if (!data) {
        return null
    }
    const cards = getCards(data)
    const charts = getCharts(data)
    const messages = getMessages(data)
    const expected = charts.length || data.report === 'distribution'
    if (expected && !charts.some(chart => chart.rows.length)) {
        messages.push('Нет данных для диаграмм.')
    }
    return { cards, charts, messages }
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
