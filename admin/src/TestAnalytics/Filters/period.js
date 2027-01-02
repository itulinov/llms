function dayFormatter(timeZone) {
    return new Intl.DateTimeFormat('sv-SE', {
        timeZone, year: 'numeric', month: '2-digit', day: '2-digit'
    })
}

function dayAt(clock, instant) {
    const day = clock.format(instant)
    return day.padStart(10, '0')
}

export function getCalendar(query) {
    if (query.calendar) {
        return query.calendar
    }
    const clock = dayFormatter(query.timezone)
    const start = Date.parse(query.period.from)
    const end = Date.parse(query.period.to)
    const from = query.period.from ? dayAt(clock, start) : ''
    const to = query.period.to ? dayAt(clock, end - 1) : ''
    return { from, to }
}

// При переводе часов с 00:01 на 23:01 местная дата временно
// возвращается назад. Проверяем полночь с прежним смещением зоны.
function firstMidnight(clock, target, found) {
    const { timeZone } = clock.resolvedOptions()
    const time = new Intl.DateTimeFormat('en-GB', {
        timeZone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit',
        second: '2-digit'
    })
    function localStamp(at) {
        const date = dayAt(clock, at)
        const hours = time.format(at)
        return Date.parse(date + 'T' + hours + 'Z')
    }
    const before = found - 43200000
    const earlier = target + before - localStamp(before)
    return earlier < found && localStamp(earlier) === target ? earlier : found
}

// Ищем первый момент местной даты. У полуночи может быть два вхождения
// или ни одного. Для верхней границы пропускаем весь выбранный день.
function boundary(clock, day, end) {
    const stamp = Date.parse(day + 'T00:00:00Z')
    if (!Number.isFinite(stamp)) {
        return ''
    }
    const date = new Date(stamp)
    const iso = date.toISOString()
    if (iso.slice(0, 10) !== day) {
        return ''
    }
    const target = stamp + (end ? 86400000 : 0)
    let low = target - 86400000
    let high = target + 86400000
    while (low < high) {
        const middle = Math.floor((low + high) / 2)
        const local = dayAt(clock, middle)
        if (local < day || end && local === day) {
            low = middle + 1
        } else {
            high = middle
        }
    }
    const first = firstMidnight(clock, target, low)
    const selected = end ? first - 1 : first
    if (dayAt(clock, selected) !== day) {
        return ''
    }
    const instant = new Date(first)
    return instant.toISOString()
}

// Дополнительные ограничения допускают одну границу. Уже подготовленные
// метки с временем не переводим повторно при обновлении запроса.
export function dateLimits(range, timezone) {
    const clock = dayFormatter(timezone)
    const limits = {}
    for (const key of ['from', 'to']) {
        const date = range[key]
        if (date !== undefined) {
            limits[key] = date.length === 10
                ? boundary(clock, date, key === 'to') : date
        }
    }
    return limits
}

export function describeDates(period, timezone) {
    const { from, to } = getCalendar({ period, timezone })
    const start = from ? ' с ' + displayDay(from) : ''
    const end = to ? ' по ' + displayDay(to) : ''
    return start + end
}

export function editCalendar(draft, patch) {
    const dates = getCalendar(draft)
    const { from, to, timezone = draft.timezone } = { ...dates, ...patch }
    const clock = dayFormatter(timezone)
    const start = boundary(clock, from, false)
    const end = boundary(clock, to, true)
    const period = { basis: draft.period.basis, from: start, to: end }
    return { ...draft, calendar: { from, to }, period, timezone }
}

export function getTimezones(zone) {
    const names = Intl.supportedValuesOf('timeZone')
    const labels = { [zone]: zone, UTC: 'UTC' }
    for (const name of names) {
        labels[name] = name
    }
    return labels
}

function displayDay(day) {
    const [year, month, date] = day.split('-')
    return date + '.' + month + '.' + year
}

export function describePeriod(applied, serverTime) {
    const { from, to } = getCalendar(applied)
    const range = displayDay(from) + ' — ' + displayDay(to)
    if (!serverTime) {
        return { range, generated: '' }
    }
    const clock = new Intl.DateTimeFormat('ru-RU', {
        timeZone: applied.timezone, year: 'numeric', month: '2-digit',
        day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit'
    })
    const at = new Date(serverTime)
    const generated = clock.format(at)
    return { range, generated }
}
