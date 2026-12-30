import { parseTestPercent } from './numbers.js'
import { getPassingModes } from './sections.js'
import { getThresholdTextByMode } from './summary.js'

export function getPassingRule({ test, sections }, required) {
    const modes = getPassingModes()
    const overall = test.passingMode !== modes.none
    const local = sections.filter(row => row.passingMode !== modes.none)
    if (overall && test.passing === null && test.passingPoints === null) {
        return 'Укажите порог или выберите «Без проходного балла».'
    }

    if (required && local.some(row => row.thresholdWarning)) {
        return 'Проверьте проходные баллы в настройках разделов.'
    }

    const combined = required && local.length > 0
    const conditions = []
    if (overall) {
        const value = getThresholdTextByMode(test)
        conditions.push('достичь общего порога (' + value + ')')
    }
    if (combined) {
        conditions.push('пройти все разделы с порогом')
    }

    const rule = conditions.length
        ? 'Для прохождения нужно ' + conditions.join(' и ') + '.'
        : 'Диагностический тест. Отметки «Пройден» и «Не пройден» не ставятся.'
    if (local.length && !required) {
        return rule + ' Результаты разделов рассчитываются отдельно ' +
            'и не влияют на прохождение теста.'
    }

    if (required && !local.length) {
        return rule + ' В разделах нет проходных баллов.'
    }

    return rule
}

const boundariesField = 'data.grading_scale.boundaries'

export function getBoundaryPath(index) {
    return boundariesField + '[' + index + ']'
}

function scaleError(field, message) {
    const error = new RangeError(message)
    error.field = field
    return error
}

// И черновик после разбора процентов, и ответ API содержат числа.
// Сравниваем их в порядке ввода, без сортировки и округления.
export function getScaleError({ enabled, boundaries }) {
    if (enabled && !boundaries.length) {
        return scaleError(boundariesField, 'Добавьте хотя бы одну границу шкалы')
    }
    for (const [index, boundary] of boundaries.entries()) {
        const path = getBoundaryPath(index)
        const { percent, grade } = boundary
        if (typeof grade !== 'string' || grade.includes('\0')) {
            return scaleError(path + '.grade', 'Некорректное название оценки')
        }
        if (!enabled) {
            continue
        }
        if (index === 0 && percent !== 0) {
            const message = 'Первая граница шкалы должна быть равна 0%'
            return scaleError(path + '.percent', message)
        }
        if (index > 0 && percent <= boundaries[index - 1].percent) {
            const message = 'Границы шкалы должны строго возрастать'
            return scaleError(path + '.percent', message)
        }
        // Используем то же множество пробельных символов, что strings.TrimSpace.
        if (!/\P{White_Space}/u.test(grade)) {
            return scaleError(path + '.grade', 'Заполните название оценки')
        }
    }
    return null
}

function getBoundaryBody(boundary, index) {
    const field = getBoundaryPath(index) + '.percent'
    const percent = parseTestPercent(boundary.percent, field)
    if (percent === null) {
        throw scaleError(field, 'Укажите процент границы шкалы')
    }
    return { percent, grade: boundary.grade }
}

export function getGradingScaleBody(scale) {
    const boundaries = scale.boundaries.map(getBoundaryBody)
    const body = { enabled: scale.enabled, boundaries }
    const error = getScaleError(body)
    if (error) {
        throw error
    }
    return body
}
