function localStamp(date) {
    const year = date.getFullYear()
    const month = date.getMonth()
    const day = date.getDate()
    const hours = date.getHours()
    const minutes = date.getMinutes()
    const seconds = date.getSeconds()
    const millis = date.getMilliseconds()
    const local = new Date(0)
    local.setUTCFullYear(year, month, day)
    local.setUTCHours(hours, minutes, seconds, millis)
    const stamp = local.toISOString()
    return stamp.slice(0, -1)
}

export function isAssignmentTime(value) {
    if (typeof value !== 'string') {
        return false
    }
    const pattern = /^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d+)?/
    const match = pattern.exec(value)
    if (!match || value.startsWith('0000')) {
        return false
    }
    const zone = value.slice(match[0].length)
    if (!/^(Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(zone)) {
        return false
    }
    // Date нормализует, например, 31 апреля и 24:00 до следующего дня.
    const day = new Date(match[1] + 'Z')
    const instant = new Date(value)
    const year = instant.getUTCFullYear()
    const calendar = day.getTime()
    if (!(year >= 1 && year <= 9999) || !Number.isFinite(calendar)) {
        return false
    }
    const stamp = day.toISOString()
    return stamp.startsWith(match[1])
}

export function formatAssignmentDate(value) {
    if (value == null) {
        return ''
    }
    const date = new Date(value)
    const stamp = localStamp(date)
    return stamp.replace(/(:00)?\.000$/, '')
}

// Поле datetime-local не содержит смещения и хранит максимум миллисекунды.
// Для неизменённого значения сохраняем и микросекунды PostgreSQL, и точное
// вхождение часа, который встречается дважды при переводе часов назад.
export function parseAssignmentDate(value, field, original = null) {
    if (value === '') {
        return null
    }
    const pattern = /^(\d{4}-\d\d-\d\dT\d\d:\d\d)(?:(:\d\d)(?:\.(\d{1,3}))?)?$/
    const match = pattern.exec(value)
    if (match && !value.startsWith('0000')) {
        const fraction = (match[3] ?? '').padEnd(3, '0')
        const stamp = match[1] + (match[2] ?? ':00') + '.' + fraction
        if (original) {
            const previous = new Date(original)
            if (localStamp(previous) === stamp) {
                return original
            }
        }
        const date = new Date(stamp)
        const year = date.getUTCFullYear()
        if (year >= 1 && year <= 9999 && localStamp(date) === stamp) {
            const utc = date.toISOString()
            if (utc !== '0001-01-01T00:00:00.000Z') {
                return utc
            }
        }
    }
    const problem = new RangeError('Укажите существующую дату и время')
    problem.field = field
    throw problem
}

function microseconds(value) {
    const fraction = /\.(\d+)/.exec(value)
    const digits = (fraction?.[1] ?? '').padEnd(6, '0')
    const tail = digits.slice(3, 6)
    return Number(tail)
}

export function isEarlier(first, second) {
    const difference = Date.parse(first) - Date.parse(second)
    return difference < 0 ||
        difference === 0 && microseconds(first) < microseconds(second)
}
