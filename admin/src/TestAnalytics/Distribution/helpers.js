import { getQuestionTypes } from '../../Questions/answers.js'
import { getQuestionTypeLabels } from '../../Questions/helpers.js'
import { getPointLabel } from '../Charts/helpers.js'

export function getDistributionTitle(point) {
    const { selection, question_type, label } = point
    const types = getQuestionTypes()
    const labels = getQuestionTypeLabels()
    const note = labels[question_type]
    if (question_type === types.gap) {
        return { label: 'Длина ответа в символах · ' + label, note }
    }

    if (question_type === types.multiple && selection.number) {
        return { label: 'Выбрано вариантов · ' + selection.number, note }
    }

    const title = getPointLabel('answer', point)
    return { label: title, note }
}

export function getDistributionColumns(data) {
    const types = getQuestionTypes()
    const kind = data.items[0]?.question_type
    if (kind === types.multiple) {
        return ['choices', 'choice_rate', 'bin_count', 'bin_rate']
    }

    if (kind === types.order) {
        return ['choices', 'choice_rate', 'average_position']
    }

    if (kind === types.gap || kind === types.numerical) {
        return ['bin_count', 'bin_rate']
    }

    return ['choices', 'choice_rate']
}
