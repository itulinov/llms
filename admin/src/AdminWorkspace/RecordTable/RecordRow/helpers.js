import { statusLabels } from '../../../Structure/helpers'

export function getCellValue(field, value) {
    if (field === 'status') return statusLabels[value] || value || '—'

    if (field === 'is_dismiss') {
        return value ? 'Уволен' : 'Работает'
    }

    if (field === 'collaborator_fullname') {
        return value || 'Вакантна'
    }

    return value || '—'
}
