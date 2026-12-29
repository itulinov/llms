const localTime = new Intl.DateTimeFormat('ru-RU', {
    day: '2-digit', month: '2-digit', year: 'numeric',
    hour: '2-digit', minute: '2-digit'
})

export function formatVersionDate(timestamp) {
    const date = new Date(timestamp)
    return localTime.format(date)
}
