// Проверяем исходную строку до Number. Для сравнения достаточно знака
// и цифр целого количества миллионных долей без ведущих нулей.
function getMillionths(source) {
    const pattern = /^([+-]?)(\d*)(?:[.,](\d*))?(?:[eE]([+-]?\d+))?$/
    const parts = pattern.exec(source)
    if (!parts || (!parts[2] && !parts[3])) {
        throw new RangeError('Введите число')
    }

    const [, sign, whole, fraction = '', exponent = '0'] = parts
    const power = Number.parseInt(exponent, 10)
    const shift = 6 + power - fraction.length
    const mantissa = whole + fraction
    const digits = mantissa.replace(/^0+/, '')
    if (shift < 0 || !Number.isSafeInteger(power)) {
        throw new RangeError('Допустимо не более 6 знаков после запятой')
    }
    if (!digits) {
        return '0'
    }
    if (digits.length + shift > 15) {
        throw new RangeError('Модуль числа не должен превышать 999999999,999999')
    }

    const zeros = '0'.repeat(shift)
    const prefix = sign === '-' ? '-' : ''
    return prefix + digits + zeros
}

export function parseAnswerNumber(input, field = 'value') {
    const source = input.trim()
    if (!source) {
        return null
    }

    const units = getMillionths(source)
    if (field === 'tolerance' && units.startsWith('-')) {
        throw new RangeError('Допуск не может быть отрицательным')
    }

    const decimal = source.replace(',', '.')
    const value = Number(decimal)
    const serialized = JSON.stringify(value)
    const savedUnits = getMillionths(serialized)
    if (savedUnits !== units) {
        throw new RangeError('Невозможно сохранить число без округления')
    }
    return value === 0 ? 0 : value
}

export function getQuestionTypes() {
    return {
        single: 'multiple_choice',
        multiple: 'multiple_response',
        gap: 'gap_fill',
        numerical: 'numerical_fill_in_blank',
        match: 'match_item',
        order: 'order'
    }
}

export function newAnswerId(source = globalThis.crypto) {
    if (source.randomUUID) {
        return source.randomUUID()
    }

    // Вне HTTPS randomUUID может быть недоступен. Версия 4 и вариант RFC 4122.
    const bytes = new Uint8Array(16)
    source.getRandomValues(bytes)
    bytes[6] = (bytes[6] & 0x0f) | 0x40
    bytes[8] = (bytes[8] & 0x3f) | 0x80
    const parts = Array.from(bytes, byte => {
        const digits = byte.toString(16)
        return digits.padStart(2, '0')
    })
    const hex = parts.join('')
    return hex.slice(0, 8) + '-' + hex.slice(8, 12) + '-' +
        hex.slice(12, 16) + '-' + hex.slice(16, 20) + '-' + hex.slice(20)
}

function getNewAnswerByType(type) {
    const types = getQuestionTypes()
    const id = newAnswerId()
    if (type === types.single || type === types.multiple) {
        return { id, text: '', is_correct: false }
    }

    if (type === types.numerical) {
        return { id, value: '', tolerance: '0' }
    }

    if (type === types.match) {
        const leftId = newAnswerId()
        const rightId = newAnswerId()
        const left = { id: leftId, text: '' }
        const right = { id: rightId, text: '' }
        return { id, left, right }
    }

    return { id, text: '' }
}

export function addAnswer(type, answers) {
    const answer = getNewAnswerByType(type)
    return getOrderByType(type, [...answers, answer])
}

export function changeAnswer(type, answers, index, field, value) {
    const types = getQuestionTypes()
    if (type === types.single && field === 'is_correct') {
        return answers.map((item, i) => ({ ...item, is_correct: i === index }))
    }

    const answer = answers[index]
    const next = type === types.match ? { ...answer[field], text: value } : value
    const updated = { ...answer, [field]: next }
    return answers.with(index, updated)
}

function getOrderByType(type, answers) {
    const types = getQuestionTypes()
    if (type !== types.order) {
        return answers
    }

    return answers.map((item, i) => ({ ...item, correct_order: i + 1 }))
}

export function moveAnswer(type, answers, index, direction) {
    const target = index + direction
    if (!answers[index] || !answers[target]) {
        return answers
    }
    const moved = [...answers]
    moved[index] = answers[target]
    moved[target] = answers[index]
    return getOrderByType(type, moved)
}

export function removeAnswer(type, answers, index) {
    const remaining = answers.filter((_, i) => i !== index)
    return getOrderByType(type, remaining)
}

function withLimit(data, max_choices) {
    const settings = { ...data.settings, max_choices }
    return { ...data, settings }
}

function readableText(item) {
    return typeof item?.id === 'string' && typeof item.text === 'string'
}

function readableNumber(value) {
    return value === null || Number.isFinite(value)
}

// API возвращает заполненную структуру даже для неполных черновиков.
// Не открываем повреждённый ответ сервера как набор пустых полей.
export function canEditAnswers(type, answers) {
    const types = getQuestionTypes()
    return answers.every(item => {
        if (typeof item?.id !== 'string') {
            return false
        }
        if (type === types.match) {
            return readableText(item.left) && readableText(item.right)
        }
        if (type === types.numerical) {
            return readableNumber(item.value) && readableNumber(item.tolerance)
        }
        if (type === types.single || type === types.multiple) {
            return readableText(item) && typeof item.is_correct === 'boolean'
        }
        if (type === types.order) {
            return readableText(item) && Number.isInteger(item.correct_order)
        }
        return readableText(item)
    })
}

export function getAnswerDraftByType(type, data) {
    const types = getQuestionTypes()
    if (type === types.multiple) {
        const limit = data.settings.max_choices
        const input = limit == null ? null : String(limit)
        return withLimit(data, input)
    }

    if (type === types.numerical) {
        const answers = data.answers.map(item => {
            const value = String(item.value ?? '')
            const tolerance = String(item.tolerance ?? '')
            return { ...item, value, tolerance }
        })
        return { ...data, answers }
    }

    return data
}

function parseLimit(input) {
    const source = input?.trim()
    if (!source) {
        return null
    }

    const limit = Number(source)
    if (!/^\d+$/.test(source) || !Number.isSafeInteger(limit) || limit < 1) {
        const message = 'Укажите положительное целое число вариантов'
        const error = new RangeError(message)
        error.field = 'data.settings.max_choices'
        throw error
    }
    return limit
}

function parseField(item, index, field) {
    try {
        return parseAnswerNumber(item[field], field)
    } catch (error) {
        error.field = 'data.answers[' + index + '].' + field
        const label = field === 'value' ? 'Значение' : 'Допустимое отклонение'
        error.message = 'Ответ ' + (index + 1) + ', «' + label + '». ' +
            error.message
        throw error
    }
}

export function getAnswerDataByType(type, data) {
    const types = getQuestionTypes()
    if (type === types.order) {
        const answers = getOrderByType(type, data.answers)
        return { ...data, answers }
    }

    if (type === types.multiple) {
        const limit = parseLimit(data.settings.max_choices)
        return withLimit(data, limit)
    }

    if (type === types.numerical) {
        const answers = data.answers.map((item, index) => {
            const value = parseField(item, index, 'value')
            const tolerance = parseField(item, index, 'tolerance')
            return { ...item, value, tolerance }
        })
        return { ...data, answers }
    }

    return data
}
