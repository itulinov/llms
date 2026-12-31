import { statusLabels } from '../../../Structure/helpers.js'
import {
    displayTime,
    getSourceLabels,
    getStatusLabels
} from '../../../TestAssignments/AssignmentCard/helpers.js'
import { getSavedThresholdByMode } from '../../../Tests/summary.js'
import {
    getOutcomeByStatus,
    getResultValueByField
} from '../../../TestResults/helpers.js'
import {
    formatTestPublication,
    getTestStatusLabels
} from '../../../Tests/helpers.js'
import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../../../Questions/helpers.js'

export function getRowStateByEntity(entity, row) {
    if (entity === 'test-results') {
        const name = getResultValueByField('test_name', row)
        const outcome = getResultValueByField('is_passed', row)
        const validity = getResultValueByField('validity', row)
        const description = name + ', версия ' + row.version +
            ', ' + outcome + ', ' + validity
        return { description }
    }

    if (entity === 'test-assignments') {
        const labels = getStatusLabels()
        const status = labels[row.status] ?? row.status
        const description = row.test_name + ', версия ' + row.version +
            ', ' + status
        return { description }
    }

    if (entity === 'questions') {
        const labels = getQuestionStatusLabels()
        return { description: labels[row.status] }
    }

    if (entity === 'collaborators' && row.is_dismiss) {
        return { dismissed: true, description: 'Уволен' }
    }

    return {}
}

export function getIndicatorByField(entity, field, row) {
    if (entity === 'test-results' && field === 'is_passed') {
        return getOutcomeByStatus(row.is_passed)
    }

    if (entity === 'test-results' && field === 'validity') {
        return row.validity
    }

    if (entity === 'test-assignments' && field === 'status') {
        return row.status
    }

    return null
}

function getAssignmentValueByField(field, row) {
    if (field === 'status') {
        const labels = getStatusLabels()
        return labels[row.status] ?? row.status
    }

    if (field === 'source_type') {
        const labels = getSourceLabels()
        return labels[row.source_type] ?? row.source_type
    }

    if (field === 'attempts_started') {
        return row.attempts_started + ' из ' + row.attempts_limit
    }

    if (field === 'available_from') {
        return displayTime(row.available_from, 'Сразу')
    }

    if (field === 'due_at') {
        return displayTime(row.due_at, 'Не задан')
    }

    if (field === 'assigned_at') {
        return displayTime(row.assigned_at)
    }

    return row[field] || '—'
}

export function getCellValue(entity, field, row) {
    if (entity === 'test-results') {
        return getResultValueByField(field, row)
    }

    if (entity === 'test-assignments') {
        return getAssignmentValueByField(field, row)
    }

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
