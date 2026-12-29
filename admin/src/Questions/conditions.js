// Как strings.TrimSpace в Go, считаем U+0085 пробелом, а U+FEFF частью текста.
export function hasQuestionText(value) {
    return typeof value === 'string' && /\P{White_Space}/u.test(value)
}

export function getConditionOperators() {
    return {
        eq: 'eq',
        contains: 'contains',
        gt: 'gt',
        lt: 'lt',
        gte: 'gte',
        lte: 'lte',
        range: 'range',
        tolerance: 'tolerance'
    }
}

export function getTextOperatorLabels() {
    const operators = getConditionOperators()
    return {
        [operators.eq]: 'Равно',
        [operators.contains]: 'Содержит'
    }
}

export function getNumericOperatorLabels() {
    const operators = getConditionOperators()
    return {
        [operators.eq]: 'Равно',
        [operators.gt]: 'Больше',
        [operators.lt]: 'Меньше',
        [operators.gte]: 'Больше или равно',
        [operators.lte]: 'Меньше или равно',
        [operators.range]: 'В диапазоне',
        [operators.tolerance]: 'С допустимой погрешностью'
    }
}

export function getExtraFieldByOperator(operator) {
    const operators = getConditionOperators()
    if (operator === operators.range) {
        return 'upper_bound'
    }

    if (operator === operators.tolerance) {
        return 'tolerance'
    }

    return null
}

export function getOperandLabelByField(field, operator) {
    const operators = getConditionOperators()
    if (field === 'value' && operator === operators.range) {
        return 'От'
    }

    if (field === 'upper_bound') {
        return 'До'
    }

    if (field === 'tolerance') {
        return 'Допустимое отклонение'
    }

    return 'Значение'
}

// Оператор меняет только дополнительный операнд. Исходная строка остаётся
// доступна до подтверждения, в том числе при незаконченном вводе числа.
export function getOperatorPrompt(answer, operator) {
    const field = getExtraFieldByOperator(answer.operator)
    if (!field || operator === answer.operator || !answer[field].trim()) {
        return null
    }

    const label = getOperandLabelByField(field, answer.operator)
    return {
        title: 'Изменение условия проверки',
        message: 'Значение поля «' + label + '» будет удалено. Продолжить?',
        confirm: 'Изменить условие'
    }
}

export function getAnswerByOperator(answer, operator) {
    if (operator === answer.operator) {
        return answer
    }

    const { id, text, value } = answer
    if (text !== undefined) {
        return { id, operator, text }
    }

    const field = getExtraFieldByOperator(operator)
    if (field) {
        return { id, operator, value, [field]: '' }
    }

    return { id, operator, value }
}
