import { statusLabels } from '../../../Structure/helpers.js'
import { getSavedThresholdByMode } from '../../../Tests/summary.js'
import {
    formatTestPublication,
    getTestStatusLabels
} from '../../../Tests/helpers.js'
import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../../../Questions/helpers.js'

export function getRowStateByEntity(entity, row) {
    if (entity === 'questions') {
        const labels = getQuestionStatusLabels()
        return { description: labels[row.status] }
    }

    if (entity === 'collaborators' && row.is_dismiss) {
        return { dismissed: true, description: 'Уволен' }
    }

    return {}
}

export function getCellValue(entity, field, row) {
    const value = row[field]
    if (entity === 'tests' && field === 'passing_mode') {
        return getSavedThresholdByMode(row)
    }

    if (entity === 'tests' && field === 'published_version') {
        return formatTestPublication(row)
    }

    if (entity === 'tests' && field === 'status') {
        const labels = getTestStatusLabels()
        return labels[value] ?? value
    }

    if (entity === 'questions' && field === 'type') {
        const labels = getQuestionTypeLabels()
        return labels[value] || value || '—'
    }

    if (field === 'role') {
        return value === 'admin' ? 'Администратор' : value
    }

    if (field === 'is_active') {
        return value ? 'Активен' : 'Заблокирован'
    }

    if (field === 'fullname') {
        return value || ''
    }

    if (field === 'status') {
        return statusLabels[value] || value || '—'
    }

    if (field === 'is_dismiss') {
        return value ? 'Уволен' : 'Работает'
    }

    if (field === 'collaborator_fullname') {
        return value || 'Вакантна'
    }

    return value === 0 ? 0 : value || '—'
}
