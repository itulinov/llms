import { displayTime } from '../../../TestAssignments/AssignmentCard/helpers.js'
import { getTimeFields, getTotalFields } from '../helpers.js'

export function getAttemptFields(row) {
    const due = displayTime(row.effective_due_at, 'Не задан')
    const count = String(row.issued_count)
    const times = getTimeFields(row)
    const totals = getTotalFields(row)
    const credit = row.is_credited ? 'Да' : 'Нет'
    return [
        ...times, ...totals,
        ['Фактический срок', due],
        ['Выдано вопросов', count],
        ['Засчитана', credit],
        ['UUID попытки', row.id]
    ]
}
