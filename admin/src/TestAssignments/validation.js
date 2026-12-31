export function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

// При неполном вводе datetime-local возвращает ту же строку, что и
// пустое поле. Кнопки вне формы обходят браузерную проверку при submit.
export function validDateInputs(root, reportError) {
    const selector = 'input[type="datetime-local"]:invalid'
    const input = root?.querySelector(selector)
    if (!input) {
        return true
    }
    const message = 'Укажите дату и время полностью или очистите поле.'
    reportError({ field: input.dataset.field, message })
    return false
}
