const messages = {
    400: 'Проверьте поля.',
    401: 'Сессия завершена.',
    403: 'Доступ запрещён.',
    404: 'Объект не найден.',
    409: 'Конфликт версии или недопустимая кадровая операция. Обновите данные.',
    413: 'Размер запроса превышает допустимый предел.'
}

function getMessageByStatus(status, details) {
    const { error, message } = details ?? {}
    if (status === 409 && error === 'position_not_active') {
        return 'Назначить сотрудника можно только на действующую должность.'
    }

    if (status === 409 && error === 'position_org_change') {
        return 'Выберите подразделение текущей организации должности.'
    }

    if (typeof message === 'string' && message.trim()) {
        return message
    }

    if (status === 409 && error === 'question_revision_conflict') {
        return 'Вопрос был изменён другим пользователем.'
    }

    if (status === 409 && error === 'question_status_confirmation_required') {
        return 'Подтвердите изменение статуса вопроса.'
    }

    return messages[status] || 'Сервис временно недоступен.'
}

async function readBinary(response, maxBytes) {
    const { body, headers } = response
    const length = headers.get('Content-Length')
    if (response.status !== 200 || Number(length) > maxBytes) {
        await body?.cancel()
        throw new Error('Недопустимый размер или статус файла.')
    }
    if (!body || maxBytes === undefined) {
        return response.blob()
    }

    // Длина может отсутствовать или относиться к сжатому ответу.
    const reader = body.getReader()
    const parts = []
    let size = 0
    try {
        while (true) {
            const { done, value } = await reader.read()
            if (done) {
                const type = headers.get('Content-Type') ?? ''
                return new Blob(parts, { type })
            }
            size += value.byteLength
            if (size > maxBytes) {
                await reader.cancel()
                throw new Error('Превышен допустимый размер файла.')
            }
            parts.push(value)
        }
    } finally {
        reader.releaseLock()
    }
}

export async function structureApi(path, method = 'GET', body, signal, options) {
    const extra = options?.headers
    const headers = body ? { ...extra, 'Content-Type': 'application/json' } : {}
    const controller = new AbortController()
    const requestSignal = signal
        ? AbortSignal.any([signal, controller.signal])
        : controller.signal
    const timeout = options?.timeout ?? 10000
    const timer = setTimeout(() => controller.abort(), timeout)
    try {
        const response = await fetch('/api/admin/' + path, {
            method,
            signal: requestSignal,
            headers,
            body: body ? JSON.stringify(body) : undefined
        })
        if (response.status === 204 && !options?.binary) {
            return null
        }
        let data = null
        try {
            if (response.ok && options?.binary) {
                const blob = await readBinary(response, options.maxBytes)
                requestSignal.throwIfAborted()
                return { blob, headers: response.headers }
            }
            if (response.ok && options?.parse) {
                const text = await response.text()
                data = options.parse(text, response.headers)
            } else {
                data = await response.json()
            }
        } catch (cause) {
            requestSignal.throwIfAborted()
            if (response.ok) {
                throw new Error('Не удалось прочитать ответ сервера.', { cause })
            }
        }
        if (response.ok) {
            return data
        }

        const message = getMessageByStatus(response.status, data)
        const error = new Error(message)
        error.status = response.status
        error.code = data?.error
        error.field = data?.field
        error.details = data
        throw error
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
