// PostgreSQL возвращает numeric без экспоненты, иногда с нулями справа.
// Числа, которые Number изменил бы при записи, допустимы только внутри
// дополнительных данных размещения. Передаём их исходные литералы в PUT.
export function parseTestJSON(text) {
    return JSON.parse(text, (key, value, context) => {
        if (typeof value !== 'number') {
            return value
        }
        const { source } = context
        const decimal = String(value)
        if (source === decimal) {
            return value
        }
        if (source.startsWith(decimal) && source.includes('.')) {
            const suffix = source.slice(decimal.length)
            if (/^\.?0+$/.test(suffix)) {
                return value
            }
        }
        return JSON.rawJSON(source)
    })
}

function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

// Сначала проверяем запись, затем собираем целое число сотых или
// десятитысячных. В допустимых диапазонах все такие целые точны в Number.
function decimalUnits(input, scale, field, message) {
    const parts = /^\+?(\d*)(?:[.,](\d*))?$/.exec(input)
    if (!parts || (!parts[1] && !parts[2])) {
        invalid(field, message)
    }

    const [, whole, fraction = ''] = parts
    if (fraction.length > scale) {
        invalid(field, message)
    }
    const digits = whole + fraction.padEnd(scale, '0')
    const units = Number(digits)
    if (!Number.isSafeInteger(units)) {
        invalid(field, message)
    }
    return units
}

export function parseTestPercent(input, field = 'passing_percent') {
    const source = input.trim()
    if (!source) {
        return null
    }

    const message = 'Укажите процент от 0 до 100 с точностью до двух знаков'
    const units = decimalUnits(source, 2, field, message)
    if (units > 10000) {
        invalid(field, message)
    }
    return units / 100
}

export function parseTestPointUnits(input, field = 'points') {
    const source = input.trim()
    if (!source) {
        return null
    }

    const message = 'Укажите баллы от 0,0001 до 99999999,9999 ' +
        'с точностью до четырёх знаков'
    const units = decimalUnits(source, 4, field, message)
    if (units < 1 || units > 999999999999) {
        invalid(field, message)
    }
    return units
}

export function parseTestPoints(input, field) {
    const units = parseTestPointUnits(input, field)
    return units === null ? null : units / 10000
}

export function isTestInteger(value) {
    return Number.isInteger(value) && value > 0 && value <= 2147483647
}

export function parseTestInteger(input, field) {
    const source = input.trim()
    if (!source) {
        return null
    }

    const value = /^\+?\d+$/.test(source) ? Number(source) : null
    if (!isTestInteger(value)) {
        invalid(field, 'Укажите целое число от 1 до 2147483647')
    }
    return value
}

export function formatTestMinutes(seconds) {
    if (seconds == null) {
        return ''
    }
    if (seconds % 3 === 0) {
        return String(seconds / 60)
    }

    const minutes = Math.floor(seconds / 60)
    return minutes + ' мин ' + seconds % 60 + ' с'
}

export function parseTestMinutes(input, field = 'time_limit_seconds', saved) {
    const source = input.trim()
    if (!source) {
        return null
    }
    if (saved && source === formatTestMinutes(saved)) {
        return saved
    }

    // Конечная десятичная дробь минут даёт целые секунды только
    // при шаге 0,05 минуты (3 секунды). Убираем лишь конечные нули дроби.
    const decimal = /[.,]/.test(source) ? source.replace(/0+$/, '') : source
    const message = 'Длительность должна составлять от 1 до 2147483647 ' +
        'целых секунд. Введите минуты с шагом 0,05'
    const hundredths = decimalUnits(decimal, 2, field, message)
    const seconds = hundredths / 5 * 3
    if (hundredths % 5 !== 0 || !isTestInteger(seconds)) {
        invalid(field, message)
    }
    return seconds
}
