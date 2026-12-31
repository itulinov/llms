import { getTestNumberText } from '../../../../Tests/numbers.js'
import {
    getAnswerTextByType,
    indexQuestion
} from '../../../../Tests/TestCard/Preview/Result/helpers.js'
import { getEventTypes } from '../../../helpers.js'
import { getGradeByStatus, protocolTime } from '../helpers.js'

function getActionByType(row) {
    const types = getEventTypes()
    if (row.event_type === types.cleared) {
        return 'Ответ очищен'
    }

    if (row.event_type === types.legacy) {
        return 'Перенесённый ответ'
    }

    return row.attempt_number === null
        ? 'Ответ принят'
        : 'Отправка №' + row.attempt_number
}

export function getAnswerHistory(question, data) {
    if (!data) {
        return []
    }
    const index = indexQuestion(question)
    return data.items.map(row => {
        const sequence = getTestNumberText(row.sequence_number)
        const action = getActionByType(row)
        const time = protocolTime(row.answered_at)
        const answer = row.answer
            ? getAnswerTextByType(question, row.answer, index)
            : ''
        const grade = row.answer ? getGradeByStatus(row.is_correct) : ''
        const score = getTestNumberText(row.score)
        const points = score ? 'Баллы — ' + score.replace('.', ',') : ''
        return { sequence, action, time, answer, grade, points }
    })
}
