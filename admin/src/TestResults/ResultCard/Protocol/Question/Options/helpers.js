import { getQuestionTypes } from '../../../../../Questions/answers.js'

function choiceSet(answer) {
    if (!answer) {
        return new Set()
    }
    const ids = answer.option_ids ?? [answer.option_id]
    const keys = ids.map(id => id.toLowerCase())
    return new Set(keys)
}

function getMarkBySelection(selected, correct, answered) {
    if (selected) {
        return correct ? 'Выбрано верно' : 'Лишний выбор'
    }

    if (correct) {
        return answered ? 'Пропущен правильный вариант' : 'Правильный вариант'
    }

    return ''
}

export function getOptionsByType(row) {
    const types = getQuestionTypes()
    if (row.type === types.gap || row.type === types.numerical) {
        return null
    }

    if (row.type === types.match) {
        return { title: 'Слева', items: row.left, right: row.right }
    }

    if (row.type === types.order) {
        return { title: 'Исходный порядок', items: row.options }
    }

    const selected = choiceSet(row.answer)
    const correct = choiceSet(row.correct_answers[0])
    const items = row.options?.map(option => {
        const key = option.id.toLowerCase()
        const chosen = selected.has(key)
        if (row.answer && row.is_correct === null) {
            const mark = chosen ? 'Выбор сотрудника' : ''
            return { ...option, chosen, mark }
        }
        const expected = correct.has(key)
        const mark = getMarkBySelection(chosen, expected, row.answer)
        return { ...option, chosen, expected, mark }
    })
    return { title: 'Выданные варианты', items }
}
