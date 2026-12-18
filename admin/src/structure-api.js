const messages = {
    400: 'Проверьте поля.',
    401: 'Сессия завершена.',
    403: 'Доступ запрещён.',
    404: 'Объект не найден.',
    409: 'Конфликт версии или недопустимая кадровая операция. Обновите данные.'
}

export async function structureApi(path, method = 'GET', body, signal) {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), 10000)
    try {
        const response = await fetch('/api/admin/' + path, {
            method,
            signal: signal
                ? AbortSignal.any([signal, controller.signal])
                : controller.signal,
            headers: body ? { 'Content-Type': 'application/json' } : {},
            body: body ? JSON.stringify(body) : undefined
        })
        if (!response.ok) {
            const error = new Error(
                messages[response.status] || 'Сервис временно недоступен.'
            )
            error.status = response.status
            if (response.status === 409) {
                const details = await response.json().catch(() => null)
                error.code = details?.error
                if (error.code === 'position_not_active') {
                    error.message = 'Назначить сотрудника можно только на действующую должность.'
                }
                if (error.code === 'position_org_change') {
                    error.message = 'Выберите подразделение текущей организации должности.'
                }
            }
            throw error
        }
        return await response.json()
    } finally {
        clearTimeout(timer)
    }
}

export async function allStructure(path) {
    const items = []
    const separator = path.includes('?') ? '&' : '?'
    while (true) {
        const page = await structureApi(
            path + separator + 'limit=100&offset=' + items.length
        )
        items.push(...page.items)
        if (!page.items.length || items.length >= page.total) return items
    }
}
