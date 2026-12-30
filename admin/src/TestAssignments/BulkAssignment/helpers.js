import { isTestUUID } from '../../Tests/testResponse.js'
import { getAssignmentPeriod, getAssignmentVersion } from '../helpers.js'
import { getRecipientGroups } from '../RecipientPicker/helpers.js'
import {
    previousWarning,
    publicationText
} from '../AssignmentCard/publications.js'

export function newBulkAssignment() {
    const groups = getRecipientGroups()
    const card = {
        include_descendants: true,
        include_reassignments: false,
        excluded_collaborator_ids: []
    }
    for (const group of groups) {
        card[group.field] = []
    }
    return card
}

function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

export function getPreviewBody(card) {
    const { test_id, include_descendants, include_reassignments } = card
    if (!isTestUUID(test_id)) {
        invalid('test_id', 'Выберите тест')
    }
    const version = getAssignmentVersion(card)
    const period = getAssignmentPeriod(card)
    const groups = getRecipientGroups()
    if (!groups.some(group => card[group.field].length)) {
        invalid('collaborator_ids', 'Выберите получателей назначения')
    }
    const fields = groups.map(group => group.field)
    const criteria = {}
    for (const field of [...fields, 'excluded_collaborator_ids']) {
        const ids = card[field].map(item => item.id)
        if (!ids.every(isTestUUID)) {
            invalid(field, 'Проверьте выбранные записи')
        }
        criteria[field] = ids
    }
    return {
        test_id, ...version, ...period, ...criteria,
        include_descendants, include_reassignments
    }
}

export function findBulkField(form, field) {
    const [name] = field.split('[')
    const key = name === 'expected_published_version' ? 'test_version_id' : name
    const controls = form.querySelectorAll('[data-field]')
    for (const control of controls) {
        if (control.dataset.field === key) {
            return control
        }
    }
    return null
}

export function assignLabel(count) {
    const single = count % 10 === 1 && count % 100 !== 11
    const ending = single ? ' сотруднику' : ' сотрудникам'
    return 'Назначить ' + count + ending
}

export function bulkConfirmation(card, counts) {
    const text = publicationText(card)
    const warning = previousWarning(card)
    const total = assignLabel(counts.recipients)
    const first = 'Впервые — ' + counts.first
    const repeat = 'Повторно — ' + counts.reassignments
    const lines = [text, warning, total + '?', first, repeat]
    const details = lines.filter(Boolean)
    return details.join('\n')
}

export function discardPrompt(closePrompt, pending) {
    if (!closePrompt?.confirming) {
        return null
    }
    const message = pending
        ? 'Сервер мог создать назначения. Закрытие не отменит операцию. ' +
            'После закрытия повторить исходный запрос будет нельзя.'
        : 'Выбранные параметры и получатели будут потеряны.'
    const answer = ok => ok ? closePrompt.finish() : closePrompt.cancel()
    return {
        title: 'Закрыть массовое назначение?', message, answer,
        confirm: 'Закрыть', origin: document.activeElement
    }
}
