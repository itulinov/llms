export function getCellValue(field, value) {
    if (field === 'is_dismiss') {
        return value ? 'Уволен' : 'Работает'
    }

    if (field === 'collaborator_fullname') {
        return value || 'Вакантна'
    }

    return value || '—'
}
