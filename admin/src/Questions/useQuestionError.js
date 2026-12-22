import { useCardError } from '../RecordCard/useCardError'

function findField(form, field) {
    const answer = /^data\.answers\[(\d+)\](?:\.(\w+)(?:\.\w+)?)?$/.exec(field)
    if (answer) {
        const rows = form.querySelectorAll('[role="group"]')
        const row = rows[answer[1]]
        const input = row?.querySelector('[name="' + answer[2] + '"]')
        const first = row?.querySelector('textarea, input[type="text"]')
        return input ?? first ?? form.querySelector('[data-field="answers"]')
    }

    const parts = field.split('.')
    const name = parts.at(-1)
    const controls = form.querySelectorAll('[data-field], [name]')
    for (const element of controls) {
        if (element.name === name || element.dataset.field === name) {
            return element
        }
    }
    return null
}

export function useQuestionError(setPage, onUnauthorized) {
    return useCardError(setPage, onUnauthorized, findField)
}
