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

function optionText(options, id) {
    const row = options.find(option => option.id === id)
    return row?.text ?? '—'
}

export function getAnswerTextByType(row, answer) {
    if (!answer) {
        return 'Пропущено'
    }

    if (answer.option_id) {
        return optionText(row.options, answer.option_id)
    }

    if (answer.pairs) {
        const pairs = answer.pairs.map(pair => {
            const left = optionText(row.left, pair.left_id)
            const right = optionText(row.right, pair.right_id)
            return left + ' → ' + right
        })
        return pairs.join('\n')
    }

    if (answer.option_ids || answer.ordered_ids) {
        const ids = answer.option_ids ?? answer.ordered_ids
        const options = ids.map(id => optionText(row.options, id))
        const separator = answer.ordered_ids ? ' → ' : ', '
        return options.join(separator)
    }

    if (answer.value != null) {
        return decimal(answer.value)
    }

    return answer.text
}

export function getReview(row) {
    if (!row.correct_answers) {
        return {}
    }
    const actual = getAnswerTextByType(row, row.answer)
    const solutions = row.correct_answers.map(a => getAnswerTextByType(row, a))
    const correct = solutions.join('\n')
    const status = row.is_correct ? 'Верно' : 'Неверно'
    const outcome = row.is_correct == null ? '' : status
    return { actual, correct, outcome }
}
