import {
    getTestNumberText,
    parsePassingPointUnits,
    parseTestInteger,
    parseTestPercent,
    parseTestPointUnits
} from './numbers.js'
import { getPassingModes, getSectionSummary } from './sections.js'
import { getPlacementPoints } from './structure.js'

export function formatPoints(units) {
    if (units === null) {
        return '—'
    }
    const whole = units / 10000n
    const remainder = String(units % 10000n)
    const padded = remainder.padStart(4, '0')
    const fraction = padded.replace(/0+$/, '')
    return fraction ? whole + ',' + fraction : String(whole)
}

export function formatRange({ minimum, maximum }) {
    const low = formatPoints(minimum)
    if (minimum === maximum) {
        return low
    }
    const high = formatPoints(maximum)
    return low + '–' + high
}

function getPointLabelByUnits(units) {
    if (units % 10000n) {
        return 'балла'
    }

    const lastTwo = units / 10000n % 100n
    if (lastTwo >= 11n && lastTwo <= 14n) {
        return 'баллов'
    }

    const last = lastTwo % 10n
    if (last === 1n) {
        return 'балл'
    }

    return last >= 2n && last <= 4n ? 'балла' : 'баллов'
}

export function getThresholdTextByMode({ passingMode, passing, passingPoints }) {
    const modes = getPassingModes()
    if (passingMode === modes.none) {
        return 'Без проходного балла'
    }

    if (passingMode === modes.points) {
        if (passingPoints === null) {
            return 'Не задан (баллы)'
        }
        const value = formatPoints(passingPoints)
        const label = getPointLabelByUnits(passingPoints)
        return value + ' ' + label
    }

    const percent = String(passing)
    return passing === null ? 'Не задан (%)' : percent.replace('.', ',') + ' %'
}

// В списке режим лежит в строке, в публикации — в настройках снимка.
// В старых разделах пустой процент означал отсутствие условия.
export function getSavedThresholdByMode(row, section = false) {
    const modes = getPassingModes()
    const passing = row.passing_percent
    const legacy = section && passing == null ? modes.none : modes.percent
    const settings = row.settings ?? row
    const passingMode = settings.passing_mode ?? legacy
    if (passingMode === modes.none) {
        return section ? 'Без проходного балла' : 'Без общего порога'
    }

    const points = passingMode === modes.points
    const value = points ? row.passing_points : passing
    if (value == null) {
        return 'Не задан'
    }

    const text = getTestNumberText(value)
    const passingPoints = points ? parsePassingPointUnits(text) : null
    return getThresholdTextByMode({ passingMode, passing, passingPoints })
}

function getThresholdByMode(row, subject) {
    const modes = getPassingModes()
    const passingMode = row.data.passing_mode
    const threshold = {
        passingMode, passing: null, passingPoints: null, thresholdWarning: ''
    }
    if (passingMode === modes.none) {
        return threshold
    }

    try {
        if (passingMode === modes.points) {
            threshold.passingPoints = parsePassingPointUnits(row.passing_points)
        } else {
            threshold.passing = parseTestPercent(row.passing_percent)
        }
        if (threshold.passing === null && threshold.passingPoints === null) {
            threshold.thresholdWarning = 'Не задан проходной балл ' + subject
        }
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        threshold.thresholdWarning = error.message
    }
    return threshold
}

function checkThreshold(summary) {
    const { minimum, passingPoints, inactive, empty } = summary
    const valid = !inactive && !empty && minimum > 0n
    if (valid && passingPoints !== null && passingPoints > minimum) {
        summary.thresholdWarning = 'Проходной балл превышает минимальную ' +
            'сумму баллов варианта'
    }
    if (summary.thresholdWarning) {
        summary.warnings.push(summary.thresholdWarning)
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
    const duration = section.time_limit_minutes.trim()
    let inactive = 0
    for (const item of section.items) {
        const question = questions[item.question_id]
        if (question.status !== 'active') {
            inactive++
            warnings.push('Неактивный вопрос «' + question.title + '»')
        }
        try {
            parseTestInteger(item.max_answer_attempts, 'max_answer_attempts')
        } catch (error) {
            if (!(error instanceof RangeError)) {
                throw error
            }
            warnings.push('Проверьте лимит попыток ответа на вопрос «' +
                question.title + '»')
        }
    }
    const threshold = getThresholdByMode(section, 'раздела')
    const summary = { ...counts, ...scores, ...threshold, inactive, duration }
    checkThreshold(summary)
    return summary
}

function add(a, b) {
    return a === null || b === null ? null : a + b
}

export function getTestSummary(card, questions) {
    const warnings = []
    const threshold = getThresholdByMode(card, 'теста')
    const sections = card.sections.map(row => summarizeSection(row, questions))
    const test = {
        count: sections.length, empty: 0, total: 0, selected: 0, required: 0,
        inactive: 0, points: 0n, minimum: 0n, maximum: 0n, ...threshold, warnings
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
    checkThreshold(test)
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
