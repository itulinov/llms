import { parseTestPercent, parseTestPointUnits } from './numbers.js'
import { getSectionSummary } from './sections.js'
import { getPlacementPoints } from './structure.js'

function passingPercent(row, warnings, required) {
    try {
        const percent = parseTestPercent(row.passing_percent)
        if (required && percent === null) {
            warnings.push('Не задан проходной балл теста')
        }
        return percent
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        warnings.push(error.message)
        return null
    }
}

// Отдельное значение помещается в безопасное целое Number. Для суммы
// большого числа размещений сохраняем все десятитысячные в BigInt.
function sumPoints(values) {
    let result = 0n
    for (const value of values) {
        result += BigInt(value)
    }
    return result
}

function getPoints(section, questions, counts) {
    const { selected, required, total, warnings } = counts
    const mandatory = []
    const optional = []
    const unknown = { points: null, minimum: null, maximum: null }
    for (const item of section.items) {
        const question = questions[item.question_id]
        const { value } = getPlacementPoints(item, question)
        try {
            const units = parseTestPointUnits(value)
            const values = item.is_required ? mandatory : optional
            values.push(units)
        } catch (error) {
            if (!(error instanceof RangeError)) {
                throw error
            }
            warnings.push('Проверьте баллы вопроса «' + question.title + '»')
            return unknown
        }
    }

    const fixed = sumPoints(mandatory)
    const rest = sumPoints(optional)
    const points = fixed + rest
    if (selected === null || selected > total || selected < required) {
        return { ...unknown, points }
    }
    if (selected === total) {
        return { points, minimum: points, maximum: points }
    }

    const count = selected - required
    optional.sort((a, b) => a - b)
    const cheapest = optional.slice(0, count)
    const dearest = optional.slice(optional.length - count)
    const minimum = fixed + sumPoints(cheapest)
    const maximum = fixed + sumPoints(dearest)
    return { points, minimum, maximum }
}

function summarizeSection(section, questions) {
    const counts = getSectionSummary(section)
    const { warnings } = counts
    const scores = getPoints(section, questions, counts)
    const passing = passingPercent(section, warnings, false)
    const duration = section.time_limit_minutes.trim()
    let inactive = 0
    for (const item of section.items) {
        const question = questions[item.question_id]
        if (question.status !== 'active') {
            inactive++
            warnings.push('Неактивный вопрос «' + question.title + '»')
        }
    }
    return { ...counts, ...scores, inactive, passing, duration }
}

function add(a, b) {
    return a === null || b === null ? null : a + b
}

export function getTestSummary(card, questions) {
    const warnings = []
    const passing = passingPercent(card, warnings, true)
    const sections = card.sections.map(row => summarizeSection(row, questions))
    const test = {
        count: sections.length, empty: 0, total: 0, selected: 0, required: 0,
        inactive: 0, points: 0n, minimum: 0n, maximum: 0n, passing, warnings
    }
    if (!sections.length) {
        warnings.push('Нет разделов')
    }
    for (const section of sections) {
        if (!section.total) {
            test.empty++
        }
        test.total += section.total
        test.required += section.required
        test.inactive += section.inactive
        test.selected = add(test.selected, section.selected)
        test.points = add(test.points, section.points)
        test.minimum = add(test.minimum, section.minimum)
        test.maximum = add(test.maximum, section.maximum)
    }
    const incomplete = sections.some(section => section.warnings.length > 0)
    if (incomplete) {
        warnings.push('Проверьте предупреждения в разделах')
    }
    test.ready = !warnings.length
    return { test, sections }
}

export function getSavedMessages(saved) {
    if (!saved.id) {
        return []
    }
    const messages = []
    if (saved.published_version != null) {
        const state = saved.has_unpublished_changes
            ? 'В конструкторе есть неопубликованные изменения.'
            : 'Конструктор соответствует последней публикации.'
        messages.push(state)
        if (saved.has_changed_questions) {
            const count = saved.changed_questions_count
            const label = 'Вопросов, изменившихся после публикации — '
            messages.push(label + count + '.')
        }
    }
    if (saved.has_archived_questions) {
        messages.push('В сохранённом тесте есть архивные вопросы.')
    }
    const readiness = saved.can_publish
        ? 'Сохранённая редакция предварительно готова к публикации.'
        : 'Сохранённая редакция пока не готова к публикации.'
    messages.push(readiness)
    return messages
}
