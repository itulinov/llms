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

function getSidesByMetric(metric, point) {
    if (metric.comparison) {
        return ['Текущий период', 'Прошлый период']
    }

    const attempts = ['average_change', 'improved', 'worsened', 'unchanged']
    if (attempts.includes(metric.id)) {
        return ['Последняя попытка', 'Первая попытка']
    }

    if (metric.id.endsWith('_change') && point?.previous_version) {
        return ['Версия ' + point.version, 'Версия ' + point.previous_version]
    }

    return []
}

export function getSelection(row, details) {
    const { query, data, error, participant, busy } = details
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
    const [current, prior] = getSidesByMetric(metric, point)
    const caption = previous ? current : prior
    const side = previous ? prior : current
    const comparison = caption ? { ...query, comparison_side } : null
    const reading = data ? getReading(data.metric) : row
    const past = previous && metric.comparison
    const value = past ? reading.previous : reading.value
    const ratio = past ? '' : reading.ratio
    const total = formatAmount(data?.total)
    const count = 'Записей в выборке — ' + total
    const status = busy ? 'Загружаем выборку…' : error?.message ?? count
    if (participant) {
        const title = 'Назначения сотрудника · ' + participant
        const summary = data ? reading.name + ' · ' + reading.value : ''
        return { title, options: [], reading, status, value: summary }
    }

    return {
        title, options, comparison, caption, side, reading, status,
        distribution, value, ratio
    }
}
