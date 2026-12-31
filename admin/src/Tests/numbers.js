// PostgreSQL возвращает numeric без экспоненты, иногда с нулями справа.
// У больших порогов, сумм и параметров размещения сохраняем исходный
// литерал, если Number изменил бы его при повторной записи.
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

export function getTestNumberText(value) {
    return JSON.isRawJSON(value) ? value.rawJSON : String(value ?? '')
}

// parseTestJSON сохраняет непредставимый литерал в JSON.rawJSON.
// В запросе оставляем сам литерал, BigInt нужен только для сравнения.
export function positiveInt64(value) {
    if (!Number.isInteger(value) && !JSON.isRawJSON(value)) {
        return null
    }
    const text = getTestNumberText(value)
    if (!/^[1-9]\d{0,18}$/.test(text)) {
        return null
    }
    const integer = BigInt(text)
    return integer <= 9223372036854775807n ? integer : null
}

function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

function decimalDigits(input, scale, field, message) {
    const parts = /^\+?(\d*)(?:[.,](\d*))?$/.exec(input)
    if (!parts || (!parts[1] && !parts[2])) {
        invalid(field, message)
    }

    const [, whole, fraction = ''] = parts
    if (fraction.length > scale) {
        invalid(field, message)
    }
    return whole + fraction.padEnd(scale, '0')
}

function decimalUnits(input, scale, field, message) {
    const digits = decimalDigits(input, scale, field, message)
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

// numeric(18,4) может превышать безопасное целое Number уже после
// переноса десятичной точки. Для сравнения с суммой нужны все 18 цифр.
export function parsePassingPointUnits(input, field = 'passing_points') {
    const source = input.trim()
    if (!source) {
        return null
    }
    const message = 'Укажите порог от 0 до 99999999999999,9999 балла ' +
        'с точностью до четырёх знаков'
    const digits = decimalDigits(source, 4, field, message)
    const significant = digits.replace(/^0+/, '')
    if (significant.length > 18) {
        invalid(field, message)
    }
    return BigInt(significant || '0')
}

// Для чисел из ответа API нужны точные единицы или признак неверного поля.
export function pointUnits(value) {
    if (!Number.isFinite(value) && !JSON.isRawJSON(value)) {
        return null
    }
    const text = getTestNumberText(value)
    try {
        return parsePassingPointUnits(text)
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        return null
    }
}

export function parsePassingPoints(input, field) {
    const units = parsePassingPointUnits(input, field)
    if (units === null) {
        return null
    }
    const whole = units / 10000n
    const remainder = String(units % 10000n)
    const fraction = remainder.padStart(4, '0')
    const literal = whole + '.' + fraction
    return parseTestJSON(literal)
}

export function isTestInteger(value) {
    return Number.isInteger(value) && value > 0 && value <= 2147483647
}

export function parseTestInteger(input, field, required = false) {
    const source = input.trim()
    if (!source && !required) {
        return null
    }

    const value = /^\+?\d+$/.test(source) ? Number(source) : null
    if (!isTestInteger(value)) {
        invalid(field, 'Укажите целое число от 1 до 2147483647')
    }
    return value
}

function getIntervalUnits() {
    return { seconds: 1n, minutes: 60n, hours: 3600n, days: 86400n }
}

export function parseTestInterval(input, unit = 'seconds') {
    const field = 'data.attempts.interval_seconds'
    const message = 'Укажите интервал от 0 до 2147483647 целых секунд'
    const source = input.trim()
    const parts = /^\+?(\d*)(?:[.,](\d*))?$/.exec(source)
    const units = getIntervalUnits()
    if (!parts || !parts[1] && !parts[2] || !Object.hasOwn(units, unit)) {
        invalid(field, message)
    }
    const whole = parts[1].replace(/^0+/, '')
    const fraction = (parts[2] ?? '').replace(/0+$/, '')
    // 1/128 суток = 0,0078125 суток. Более мелкая конечная дробь
    // ни в одной из доступных единиц не даст целого числа секунд.
    if (whole.length > 10 || fraction.length > 7) {
        invalid(field, message)
    }
    const numerator = BigInt(whole + fraction) * units[unit]
    const scale = 10n ** BigInt(fraction.length)
    if (numerator % scale !== 0n || numerator / scale > 2147483647n) {
        invalid(field, message)
    }
    return Number(numerator / scale)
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
