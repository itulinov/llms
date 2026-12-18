export function toISODate(value) {
    const localDate = /^(\d{2})\.(\d{2})\.(\d{4})$/.exec(value)
    const isoDate = localDate
        ? `${localDate[3]}-${localDate[2]}-${localDate[1]}`
        : value
    if (!/^(?!0000)\d{4}-\d{2}-\d{2}$/.test(isoDate)) {
        return ''
    }
    const parsed = new Date(isoDate)
    const valid =
        !Number.isNaN(parsed.getTime()) &&
        parsed.toISOString().slice(0, 10) === isoDate
    return valid ? isoDate : ''
}

export function displayDate(value) {
    const isoDate = toISODate(value)
    if (!isoDate) {
        return value
    }
    const [year, month, day] = isoDate.split('-')
    return `${day}.${month}.${year}`
}

export function todayISO() {
    const now = new Date()
    const year = now.getFullYear()
    const month = String(now.getMonth() + 1).padStart(2, '0')
    const day = String(now.getDate()).padStart(2, '0')
    return `${year}-${month}-${day}`
}

export function getMonth(value) {
    const date = new Date(toISODate(value) || todayISO())
    date.setUTCDate(1)
    return date
}

export function getDays(month) {
    const offset = (month.getUTCDay() + 6) % 7
    return Array.from({ length: 42 }, (_, index) => {
        const date = new Date(month)
        date.setUTCDate(index + 1 - offset)
        const year = date.getUTCFullYear()
        return year >= 1 && year <= 9999 ? date : null
    })
}

export function setDateValidity(element, invalid) {
    element?.setCustomValidity(
        invalid ? 'Введите дату в формате ДД.ММ.ГГГГ.' : ''
    )
}
