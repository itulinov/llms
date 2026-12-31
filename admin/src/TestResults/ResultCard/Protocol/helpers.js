import { displayTime } from '../../../TestAssignments/AssignmentCard/helpers.js'
import { getTestNumberText } from '../../../Tests/numbers.js'
import { getResultPageSize } from '../../helpers.js'
import { getSectionTitle } from '../Sections/helpers.js'

export function getSectionLabels(attempt) {
    const labels = {}
    for (const section of attempt.sections) {
        const key = section.section_id.toLowerCase()
        labels[key] = getSectionTitle(section)
    }
    return labels
}

// Номера событий и их общее число могут выходить за границы точности Number.
export function getProtocolPage({ data, offset }) {
    if (!data) {
        return null
    }
    const total = getTestNumberText(data.total)
    const start = BigInt(offset)
    const end = start + BigInt(data.items.length)
    const size = getResultPageSize()
    const step = BigInt(size)
    const before = start > step ? start - step : 0n
    const previous = start > 0n ? before : null
    const next = end < BigInt(total) ? end : null
    const range = previous !== null || next !== null
        ? ' · ' + (start + 1n) + '–' + end
        : ''
    return { total, range, previous, next }
}

export function protocolTime(value) {
    const time = displayTime(value)
    const fraction = value?.match(/\.(\d+)/)
    return fraction ? time + ',' + fraction[1] : time
}

export function getGradeByStatus(correct) {
    if (correct === null) {
        return 'Без оценки'
    }

    return correct ? 'Верно' : 'Неверно'
}
