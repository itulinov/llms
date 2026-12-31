import { newAnswerId as newUUID } from '../Questions/answers.js'
import { displayTime } from '../TestAssignments/AssignmentCard/helpers.js'
import { invalid } from '../TestAssignments/validation.js'
import { getTestNumberText, parsePassingPointUnits } from '../Tests/numbers.js'
import { isTestUUID } from '../Tests/testResponse.js'

export function getValidityStates() {
    return { current: 'current', expired: 'expired', invalidated: 'invalidated' }
}

export function getValidityLabels() {
    return {
        current: 'Действует',
        expired: 'Срок истёк',
        invalidated: 'Аннулирован'
    }
}

export function getOutcomeLabels() {
    return {
        passed: 'Пройден',
        failed: 'Не пройден',
        diagnostic: 'Диагностический тест'
    }
}

export function getOutcomeByStatus(passed) {
    if (passed === null) {
        return 'diagnostic'
    }

    return passed ? 'passed' : 'failed'
}

export function getResultColumns() {
    return [
        ['collaborator_fullname', 'Сотрудник'],
        ['test_name', 'Тест'],
        ['version', 'Версия'],
        ['finished_at', 'Дата завершения'],
        ['credited_attempt_number', 'Засчитанная попытка'],
        ['score', 'Баллы'],
        ['score_percent', 'Процент'],
        ['grade', 'Оценка'],
        ['is_passed', 'Результат прохождения'],
        ['valid_until', 'Срок действия'],
        ['validity', 'Состояние результата']
    ]
}

export function getResultValueByField(field, row) {
    if (field === 'finished_at') {
        return displayTime(row.finished_at)
    }

    if (field === 'valid_until') {
        return displayTime(row.valid_until, 'Бессрочно')
    }

    if (field === 'score') {
        const score = getTestNumberText(row.score)
        const maximum = getTestNumberText(row.max_score)
        return score.replace('.', ',') + ' из ' + maximum.replace('.', ',')
    }

    if (field === 'score_percent') {
        const percent = row.score_percent.toFixed(2)
        return percent.replace('.', ',') + ' %'
    }

    if (field === 'is_passed') {
        const labels = getOutcomeLabels()
        const outcome = getOutcomeByStatus(row.is_passed)
        return labels[outcome]
    }

    if (field === 'validity') {
        const labels = getValidityLabels()
        return labels[row.validity]
    }

    return row[field] ?? '—'
}

export function getResultSummaryFields(row) {
    const columns = getResultColumns()
    return columns.map(([field, label]) => {
        const value = getResultValueByField(field, row)
        return [label, value]
    })
}

export function getEventTypes() {
    return { submitted: 'submitted', cleared: 'cleared', legacy: 'legacy' }
}

export function getResultPages() {
    return {
        general: 'general',
        attempts: 'attempts',
        sections: 'sections',
        protocol: 'protocol',
        history: 'history'
    }
}

// parseTestJSON сохраняет непредставимый литерал в JSON.rawJSON.
// В запросе оставляем сам литерал, BigInt нужен только для сравнения.
export function positiveInt64(value) {
    if (!Number.isInteger(value) && !JSON.isRawJSON(value)) {
        return null
    }
    const text = getTestNumberText(value)
    if (!/^[1-9]\d{0,18}$/.test(text)) {
        return null
    }
    const integer = BigInt(text)
    return integer <= 9223372036854775807n ? integer : null
}

export function pointUnits(value) {
    if (!Number.isFinite(value) && !JSON.isRawJSON(value)) {
        return null
    }
    const text = getTestNumberText(value)
    try {
        return parsePassingPointUnits(text)
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        return null
    }
}

export function resultUUID(value) {
    if (!isTestUUID(value)) {
        throw new Error('Некорректный идентификатор данных результата.')
    }
    return value.toLowerCase()
}

export function getInvalidationRequest(saved, input) {
    const states = getValidityStates()
    const id = resultUUID(saved.id)
    const revision = positiveInt64(saved.revision)
    const available = saved.validity === states.current ||
        saved.validity === states.expired
    if (!available || !revision || saved.invalidated_at !== null) {
        throw new Error('Аннулирование результата недоступно.')
    }
    // В отличие от trim(), соответствует strings.TrimSpace на сервере.
    const reason = typeof input === 'string'
        ? input.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '')
        : ''
    if (!reason || reason.includes('\0') || !reason.isWellFormed()) {
        invalid('reason', 'Укажите причину аннулирования.')
    }
    const body = { revision: saved.revision, reason }
    const json = JSON.stringify(body)
    const encoder = new TextEncoder()
    const bytes = encoder.encode(json)
    if (bytes.length > 8192) {
        invalid('reason', 'Сократите причину аннулирования.')
    }
    const key = newUUID()
    return { id, key, body }
}
