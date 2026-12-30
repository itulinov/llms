import {
    formatPoints,
    formatRange,
    getThresholdTextByMode
} from '../../../summary.js'

export function getSummaryFields(summary) {
    const { count, empty, duration, ready } = summary
    const fields = []
    if (count !== undefined) {
        fields.push(['Разделов', count], ['Пустых разделов', empty])
    }
    const points = formatPoints(summary.points)
    const range = formatRange(summary)
    const threshold = getThresholdTextByMode(summary)
    fields.push(
        ['Всего вопросов', summary.total],
        ['К выдаче', summary.selected ?? '—'],
        ['Обязательных', summary.required],
        ['Неактивных', summary.inactive],
        ['Всего баллов', points],
        ['Баллы к выдаче', range],
        ['Проходной балл', threshold]
    )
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
