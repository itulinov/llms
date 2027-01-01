import { getTestNumberText } from '../../Tests/numbers.js'
import { getBasisLabels } from '../Filters/fields.js'

export function getMetricLabels() {
    return {
        assigned: 'Назначено', completed: 'Завершено',
        completed_rate: 'Доля завершения', unfinished: 'Незавершено',
        overdue_unstarted: 'Просрочено без запуска',
        results: 'Учтено результатов',
        passed_rate: 'Успешность', average_percent: 'Средний процент',
        average_duration: 'Средняя продолжительность',
        retries: 'Повторные попытки', invalidated: 'Аннулировано',
        launches: 'Запуски', participants: 'Участники', passed: 'Пройдено',
        expired: 'Срок истёк', percent_count: 'Результаты',
        duration_count: 'Результаты', percent_rate: 'Доля результатов',
        duration_rate: 'Доля результатов', difficulty: 'Сложность',
        choices: 'Выбрано', choice_rate: 'Доля ответов',
        bin_count: 'Ответы', bin_rate: 'Доля ответов',
        average_position: 'Средняя позиция'
    }
}

function getFormulas() {
    const assignments = 'Назначения'
    const results = 'Окончательные результаты и засчитанные попытки'
    return {
        assigned: [assignments, 'Все выдачи, включая отменённые.'],
        completed: [assignments,
            'Все завершённые, включая назначения с аннулированным итогом.'],
        completed_rate: [assignments,
            '100 × завершённые / все назначения без отменённых.'],
        unfinished: [assignments,
            'Не начатые, в процессе и с истёкшим сроком без запуска.'],
        overdue_unstarted: [assignments,
            'Истёкшие и не начатые к наступившему сроку.'],
        results: [results,
            'Число итогов с учётом фильтра действительности. ' +
            'По умолчанию аннулированные исключены.'],
        passed_rate: [results,
            '100 × успешные / оценённые. Без диагностических тестов.'],
        average_percent: [results,
            'Сумма процентов / число итогов с известным процентом.'],
        average_duration: [results,
            'Сумма секунд / число итогов с известной длительностью.'],
        retries: ['Попытки',
            'Все запуски со второго, включая впоследствии отменённые.'],
        invalidated: [assignments,
            'Завершённые назначения с датой аннулирования.']
    }
}

const percentFormat = new Intl.NumberFormat('ru-RU', {
    minimumFractionDigits: 2, maximumFractionDigits: 2
})
const numberFormat = new Intl.NumberFormat('ru-RU', {
    maximumFractionDigits: 6
})

export function formatAmount(amount, unit) {
    if (amount == null) {
        return 'Нет данных'
    }
    const text = getTestNumberText(amount)
    if (unit === 'percent' || unit === 'points_change') {
        const suffix = unit === 'percent' ? ' %' : ' п. п.'
        return percentFormat.format(text) + suffix
    }

    const suffix = { count: ' шт.', seconds: ' с' }
    return numberFormat.format(text) + (suffix[unit] ?? '')
}

function getChangeByUnit(metric) {
    const comparison = metric.comparison
    if (comparison?.absolute == null) {
        return ''
    }

    const unit = metric.unit === 'percent' ? 'points_change' : metric.unit
    const value = comparison.percentage_points ?? comparison.absolute
    const text = getTestNumberText(value)
    const prefix = Number(text) > 0 ? '+' : ''
    const difference = formatAmount(value, unit)
    return prefix + difference
}

export function getReading(metric, group, selection) {
    const { id, unit, numerator, denominator, detail_parts } = metric
    const names = getMetricLabels()
    const bases = getBasisLabels()
    const name = names[id] ?? id
    const basis = bases[metric.basis] ?? metric.basis
    const value = formatAmount(metric.value, unit)
    const sample = formatAmount(metric.sample_size)
    const excluded = formatAmount(metric.excluded)
    const used = formatAmount(numerator)
    const total = formatAmount(denominator)
    const ratio = numerator != null && denominator != null
        ? used + ' из ' + total : ''
    const change = getChangeByUnit(metric)
    const previous = formatAmount(metric.comparison?.previous, unit)
    const query = detail_parts.length
        ? { metric: id, detail_part: detail_parts[0] } : null
    if (selection && query) {
        query.group_by = group
        query.selection = selection
    }
    return {
        name, value, ratio, sample, excluded, basis, change, previous,
        metric, query
    }
}

export function getCards(data) {
    if (data.report !== 'summary') {
        return []
    }
    const formulas = getFormulas()
    const entries = Object.entries(formulas)
    const cards = []
    for (const [id, [source, formula]] of entries) {
        const metric = data.totals.find(item => item.id === id)
        if (metric) {
            const reading = getReading(metric)
            cards.push({ ...reading, source, formula })
        }
    }
    return cards
}
