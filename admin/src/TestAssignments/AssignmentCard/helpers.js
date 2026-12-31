import { isTestUUID } from '../../Tests/testResponse.js'
import { getAssignmentActions } from '../helpers.js'

const localTime = new Intl.DateTimeFormat('ru-RU', {
    day: '2-digit', month: '2-digit', year: 'numeric',
    hour: '2-digit', minute: '2-digit', second: '2-digit'
})

export function displayTime(value, empty = '—') {
    if (!value) {
        return empty
    }
    const date = new Date(value)
    return localTime.format(date)
}

export function getStatusLabels() {
    return {
        assigned: 'Назначен',
        in_progress: 'В процессе',
        completed: 'Завершён',
        expired: 'Срок истёк',
        cancelled: 'Отменён'
    }
}

export function getAvailabilityLabels() {
    return {
        waiting_start: 'Ожидает начала',
        available: 'Доступен',
        in_progress: 'Выполняется',
        waiting_next_attempt: 'Ожидает повторной попытки',
        next_attempt_available: 'Повторная попытка доступна',
        window_closed: 'Окно запуска закрыто',
        completed: 'Завершён',
        cancelled: 'Отменён'
    }
}

export function getSourceLabels() {
    return {
        manual: 'Вручную', self: 'Самостоятельно', api: 'API',
        adaptation: 'Адаптация', course: 'Курс',
        learning_program: 'Программа обучения', assessment: 'Оценка',
        rule: 'Правило', schedule: 'Расписание'
    }
}

function getAuthorBySource(saved) {
    const label = 'Автор назначения'
    const login = saved.assigned_by_login
    if (saved.source_type === 'self') {
        const author = login ?? saved.collaborator_fullname
        return [label, author, 'collaborators', saved.collaborator_id]
    }

    return [label, login, 'accounts', saved.assigned_by ? login : null]
}

export function getGeneralFields(saved) {
    const statuses = getStatusLabels()
    const sources = getSourceLabels()
    const methods = { ...sources, automatic: 'Автоматически' }
    const assigned = displayTime(saved.assigned_at)
    const author = getAuthorBySource(saved)
    const fields = [
        ['Статус', statuses[saved.status]],
        ['Источник', sources[saved.source_type] ?? saved.source_type],
        ['Способ создания', methods[saved.creation_method]],
        author,
        ['Дата назначения', assigned]
    ]
    const previous = saved.previous_assignment_id
    if (previous) {
        fields.push(['Предыдущее назначение', previous,
            'test-assignments', previous])
    }
    return fields
}

export function getProgressFields(saved) {
    const states = getAvailabilityLabels()
    const availability = states[saved.availability] ?? 'Неизвестно'
    return [
        ['Состояние доступности', availability],
        ['Использовано попыток', String(saved.attempts_started)],
        ['Максимальное количество попыток', String(saved.attempts_limit)],
        ['Осталось попыток', String(saved.attempts_remaining)],
        ['Можно начать', saved.can_start ? 'Да' : 'Нет'],
        ['Можно продолжить', saved.can_continue ? 'Да' : 'Нет'],
        ['Можно начать повторно', saved.can_start_next_attempt ? 'Да' : 'Нет'],
        ['Дата первого запуска', displayTime(saved.started_at)],
        ['Последняя активность', displayTime(saved.last_activity_at)],
        ['Фактический срок', displayTime(saved.effective_due_at)],
        ['Срок текущей попытки', displayTime(saved.expires_at)],
        ['Ближайший повторный запуск', displayTime(saved.next_attempt_at)],
        ['Дата закрытия назначения', displayTime(saved.finished_at)],
        ['Время сервера', displayTime(saved.server_time)]
    ]
}

export function getScheduleFields(record) {
    const limit = record.time_limit_seconds
    return [
        ['Доступен с', displayTime(record.available_from, 'Сразу')],
        ['Срок окончания', displayTime(record.due_at, 'Не задан')],
        ['Индивидуальный лимит', limit ? limit + ' с' : 'По публикации']
    ]
}

export function getHistoryFields(row) {
    const actions = {
        create: 'Назначение', reassign: 'Повторное назначение',
        update: 'Изменение доступности', extend: 'Продление',
        cancel: 'Отмена', self_assign: 'Самостоятельное назначение',
        bulk_create: 'Массовое назначение', invalidate: 'Аннулирование результата'
    }
    const fields = [
        ['Дата и время', displayTime(row.created_at)],
        ['Действие', actions[row.action] ?? row.action],
        ['Автор', row.actor_login]
    ]
    if (row.action === 'bulk_create') {
        fields.push(['Массовая операция', row.operation_id])
    }
    if (row.previous_assignment_id) {
        const id = row.previous_assignment_id
        fields.push(['Предыдущее назначение', id, 'test-assignments', id])
    }
    if (row.reason) {
        const label = row.action === 'invalidate'
            ? 'Причина аннулирования'
            : 'Причина отмены'
        fields.push([label, row.reason])
    }
    return fields
}

export function parseHistory(text) {
    const page = JSON.parse(text)
    const items = page.items.map(row => {
        if (!isTestUUID(row.operation_id)) {
            throw new Error('Не удалось прочитать операцию назначения.')
        }
        return { ...row, id: row.operation_id }
    })
    return { items, total: page.total }
}

export function getCommandByAction(action, record, dirty, conflict) {
    if (conflict) {
        return {
            title: 'Назначение изменилось',
            message: 'При загрузке актуальной карточки правки будут потеряны.',
            confirm: 'Загрузить актуальную карточку',
            cancel: 'Закрыть'
        }
    }

    const actions = getAssignmentActions()
    const person = record.collaborator_fullname
    if (action === actions.cancel) {
        const warning = dirty ? ' Правки сроков и лимита будут потеряны.' : ''
        return {
            title: 'Отмена назначения', confirm: 'Отменить назначение',
            message: 'Закрыть доступ к тесту для сотрудника «' + person +
                '»? Активная попытка будет отменена.' + warning
        }
    }

    if (action === actions.extend) {
        const end = displayTime(record.due_at)
        return {
            title: 'Продление назначения', confirm: 'Продлить',
            message: 'Текущий срок окончания — ' + end + '.'
        }
    }

    return {
        title: 'Повторное назначение', confirm: 'Назначить повторно',
        message: person + ' · ' + record.test_name +
            '\nВерсия предыдущего назначения — ' + record.version + '.'
    }
}
