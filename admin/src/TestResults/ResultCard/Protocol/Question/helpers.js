import { getQuestionTypeLabels } from '../../../../Questions/helpers.js'
import { getTestNumberText } from '../../../../Tests/numbers.js'
import { getReview } from '../../../../Tests/TestCard/Preview/Result/helpers.js'
import { getResultValueByField } from '../../../helpers.js'
import { getGradeByStatus, protocolTime } from '../helpers.js'

function getStateByAnswer(row) {
    if (!row.started_at) {
        return 'Вопрос не открывался'
    }

    if (row.cleared) {
        return 'Ответ очищен'
    }

    if (!row.answer) {
        return 'Нет ответа'
    }

    return getGradeByStatus(row.is_correct)
}

export function getQuestionSummary(row, labels) {
    const types = getQuestionTypeLabels()
    const title = 'Вопрос №' + row.position
    const key = row.section_id.toLowerCase()
    const section = labels[key] ?? 'Раздел ' + row.section_id
    const location = section + ' · Позиция ' + row.section_position
    const state = getStateByAnswer(row)
    const points = getPointsByScore(row)
    return { title, location, type: types[row.type], state, points }
}

function getPointsByScore(row) {
    if (row.score === null) {
        const maximum = getTestNumberText(row.max_score)
        return 'Максимум баллов — ' + maximum.replace('.', ',')
    }

    return 'Баллы — ' + getResultValueByField('score', row)
}

export function getQuestionFields(row) {
    const started = protocolTime(row.started_at)
    const deadline = protocolTime(row.question_deadline)
    const answered = protocolTime(row.answered_at)
    const count = row.max_attempts
        ? row.attempts_used + ' из ' + row.max_attempts
        : 'Нет данных'
    const fields = [
        ['Первое открытие', started],
        ['Индивидуальный срок ответа', deadline],
        ['Последний принятый ответ', answered],
        ['Использовано отправок', count]
    ]
    if (row.max_choices) {
        const limit = String(row.max_choices)
        fields.push(['Максимум вариантов', limit])
    }
    return fields
}

export function getQuestionReview(row) {
    const { actual, correct, conditions } = getReview(row)
    const answer = row.cleared ? 'Ответ очищен' : actual
    return { actual: answer, correct, conditions }
}
