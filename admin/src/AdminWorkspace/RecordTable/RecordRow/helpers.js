import { statusLabels } from '../../../Structure/helpers'

export function getCellValue(field, value) {
    if (field === 'role') return value === 'admin' ? 'Администратор' : 'Сотрудник'
    if (field === 'is_active') return value ? 'Активен' : 'Заблокирован'
    if (field === 'fullname') return value || ''

    if (field === 'status') return statusLabels[value] || value || '—'

    if (field === 'is_dismiss') {
        return value ? 'Уволен' : 'Работает'
    }

    if (field === 'collaborator_fullname') {
        return value || 'Вакантна'
    }

    return value || '—'
}
