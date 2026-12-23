function formatPoints(units) {
    if (units === null) {
        return '—'
    }
    const whole = units / 10000n
    const remainder = String(units % 10000n)
    const padded = remainder.padStart(4, '0')
    const fraction = padded.replace(/0+$/, '')
    return fraction ? whole + ',' + fraction : String(whole)
}

function formatRange({ minimum, maximum }) {
    const low = formatPoints(minimum)
    if (minimum === maximum) {
        return low
    }
    const high = formatPoints(maximum)
    return low + '–' + high
}

export function getSummaryFields(summary) {
    const { count, empty, passing, duration, ready } = summary
    const fields = []
    if (count !== undefined) {
        fields.push(['Разделов', count], ['Пустых разделов', empty])
    }
    const points = formatPoints(summary.points)
    const range = formatRange(summary)
    fields.push(
        ['Всего вопросов', summary.total],
        ['К выдаче', summary.selected ?? '—'],
        ['Обязательных', summary.required],
        ['Неактивных', summary.inactive],
        ['Всего баллов', points],
        ['Баллы к выдаче', range]
    )
    if (passing !== null || count !== undefined) {
        const percent = String(passing)
        const value = passing === null ? '—' : percent.replace('.', ',') + ' %'
        fields.push(['Проходной балл', value])
    }
    if (duration) {
        const value = duration.includes('мин') ? duration : duration + ' мин'
        fields.push(['Длительность', value])
    }
    if (count !== undefined) {
        const value = ready ? 'Готов' : 'Не готов'
        fields.push(['Предварительная готовность', value])
    }
    return fields
}
