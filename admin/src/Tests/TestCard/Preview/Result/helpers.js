import {
    getConditionOperators,
    getNumericOperatorLabels,
    getTextOperatorLabels
} from '../../../../Questions/conditions.js'

export function getResultView({ result, assignment, credited_result: credit }) {
    if (!assignment) {
        const title = 'Результат предпросмотра'
        const scores = [{ result, label: '' }]
        const sections = result.sections ?? []
        return { title, scores, sections, diagnostic: '' }
    }

    const title = assignment.is_final
        ? 'Итог назначения'
        : 'Промежуточный результат'
    if (!credit) {
        return { title, scores: [], sections: [], diagnostic: '' }
    }

    const diagnostic = credit.is_passed == null
        ? 'Диагностический тест завершён.'
        : ''
    const latest = assignment.attempt_number
    const same = latest === credit.attempt_number
    const label = same
        ? 'Засчитывается последняя попытка — ' + latest
        : 'Засчитываемая попытка — ' + credit.attempt_number
    const scores = [{ label, result: credit }]
    if (!same) {
        scores.push({ label: 'Последняя попытка — ' + latest, result })
    }
    const sections = assignment.is_final ? credit.sections : []
    return { title, scores, sections, diagnostic }
}

function decimal(value) {
    const text = JSON.isRawJSON(value) ? value.rawJSON : String(value)
    return text.replace('.', ',')
}

export function getScoreFields(result) {
    const { score, max_score, score_percent, grade } = result
    const fields = []
    if (score != null && max_score != null) {
        const points = decimal(score) + ' из ' + decimal(max_score)
        fields.push(['Баллы', points])
    }
    if (score_percent != null) {
        const rounded = score_percent.toFixed(2)
        const percent = decimal(rounded) + ' %'
        fields.push(['Выполнение', percent])
    }
    if (grade) {
        fields.push(['Оценка', grade])
    }
    return fields
}

export function getOutcomeByStatus(passed, section) {
    if (passed == null) {
        return ''
    }
    const subject = section ? 'Раздел' : 'Тест'
    return subject + (passed ? ' пройден' : ' не пройден')
}

function indexOptions(rows) {
    if (!rows) {
        return null
    }
    const texts = new Map()
    for (const row of rows) {
        const key = row.id.toLowerCase()
        texts.set(key, row.text)
    }
    return texts
}

export function indexQuestion(row) {
    const options = indexOptions(row.options)
    const left = indexOptions(row.left)
    const right = indexOptions(row.right)
    return { options, left, right }
}

// После переноса с 012 может сохраниться только UUID, без выданного текста.
function optionText(options, id) {
    if (!options) {
        return id
    }
    const key = id.toLowerCase()
    return options.get(key) ?? '—'
}

export function getAnswerTextByType(row, answer, index = indexQuestion(row)) {
    if (!answer) {
        return 'Пропущено'
    }

    if (answer.option_id) {
        return optionText(index.options, answer.option_id)
    }

    if (answer.pairs) {
        const pairs = answer.pairs.map(pair => {
            const left = optionText(index.left, pair.left_id)
            const right = optionText(index.right, pair.right_id)
            return left + ' → ' + right
        })
        return pairs.join('\n')
    }

    if (answer.option_ids || answer.ordered_ids) {
        const ids = answer.option_ids ?? answer.ordered_ids
        const options = ids.map(id => optionText(index.options, id))
        const separator = answer.ordered_ids ? ' → ' : ', '
        return options.join(separator)
    }

    if (answer.value != null) {
        return decimal(answer.value)
    }

    return answer.text
}

function getConditionTextByOperator(condition) {
    const { operator, text, value, upper_bound, tolerance } = condition
    if (text !== undefined) {
        const labels = getTextOperatorLabels()
        return labels[operator] + ' «' + text + '»'
    }

    const operators = getConditionOperators()
    const number = decimal(value)
    if (operator === operators.range) {
        const upper = decimal(upper_bound)
        return 'От ' + number + ' до ' + upper + ' включительно'
    }

    if (operator === operators.tolerance) {
        return number + ' ± ' + decimal(tolerance)
    }

    const labels = getNumericOperatorLabels()
    return labels[operator] + ' ' + number
}

export function getReview(row) {
    if (!row.correct_answers && !row.correct_conditions) {
        return {}
    }
    const index = indexQuestion(row)
    const format = answer => getAnswerTextByType(row, answer, index)
    const actual = format(row.answer)
    const status = row.is_correct ? 'Верно' : 'Неверно'
    const outcome = row.is_correct == null ? '' : status
    if (row.correct_conditions) {
        const conditions = row.correct_conditions.map(getConditionTextByOperator)
        return { actual, conditions, outcome }
    }

    const solutions = row.correct_answers.map(format)
    const correct = solutions.join('\n')
    return { actual, correct, outcome }
}
