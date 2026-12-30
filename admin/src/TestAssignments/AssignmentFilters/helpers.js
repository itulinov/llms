import { isTestUUID } from '../../Tests/testResponse.js'
import { isEarlier, parseAssignmentDate } from '../dates.js'

function invalid(field, message) {
    const error = new RangeError(message)
    error.field = field
    throw error
}

// Имена из полей выбора нужны только для отображения в панели.
export function getAssignmentFilters(draft) {
    const filters = {}
    const fields = ['status', 'source_type', 'test_id', 'collaborator_id']
    for (const field of fields) {
        if (draft[field]) {
            filters[field] = draft[field]
        }
    }
    if (draft.test_id && draft.test_version_id) {
        filters.test_version_id = draft.test_version_id
    }
    const operation = draft.operation_id?.trim()
    if (operation) {
        if (!isTestUUID(operation)) {
            invalid('operation_id', 'Укажите UUID операции назначения')
        }
        filters.operation_id = operation
    }
    for (const field of ['available_from', 'due_from', 'due_to']) {
        if (draft[field]) {
            filters[field] = parseAssignmentDate(draft[field], field)
        }
    }
    const { due_from, due_to } = filters
    if (due_from && due_to && isEarlier(due_to, due_from)) {
        invalid('due_to', 'Верхняя граница срока раньше нижней')
    }
    return filters
}

export function getFilterForm({ state, params, updateState }) {
    const card = state.filterDraft ?? state.filterValues ?? {}
    const change = fields => {
        const filterDraft = { ...card, ...fields }
        updateState({ filterDraft, filterError: null })
    }
    const update = (name, value) => change({ [name]: value })

    function apply(event) {
        event.preventDefault()
        try {
            const filters = getAssignmentFilters(card)
            params({ filters, filterValues: card, filterDraft: null })
        } catch (error) {
            updateState({ filterError: error.message })
            const selector = '[data-field="' + error.field + '"]'
            event.currentTarget.querySelector(selector)?.focus()
        }
    }

    function reset() {
        params({
            filters: {}, filterValues: null, filterDraft: null, filterError: null
        })
    }

    return { card, change, update, apply, reset }
}
