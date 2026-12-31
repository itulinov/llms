import { isEarlier, parseAssignmentDate } from '../../TestAssignments/dates.js'
import { invalid } from '../../TestAssignments/validation.js'
import { isTestUUID } from '../../Tests/testResponse.js'
import { getOutcomeLabels, getValidityLabels } from '../helpers.js'

// Подразделение могли перенести после начала теста. Для поиска по снимку
// его выбор не должен зависеть от текущей принадлежности организации.
export function getSnapshotPickers({ card, change }, onUnauthorized) {
    const lookup = { skipSelected: true, onUnauthorized }
    const name = ['Название', row => row.name]
    const org = {
        path: 'orgs', id: card.org_id, name: card.org_name,
        lookup: { ...lookup, field: 'org_id' },
        columns: [name, ['Код', row => row.code]],
        onChange: row => change({ org_id: row?.id, org_name: row?.name })
    }
    const subdivision = {
        path: 'subdivisions', id: card.subdivision_id,
        name: card.subdivision_name,
        lookup: { ...lookup, field: 'subdivision_id' },
        columns: [name, ['Организация', row => row.org_name]],
        onChange: row => change({
            subdivision_id: row?.id, subdivision_name: row?.name
        })
    }
    return { org, subdivision }
}

export function getResultFilters(draft) {
    const filters = {}
    const ids = ['collaborator_id', 'test_id', 'org_id', 'subdivision_id']
    if (draft.test_id) {
        ids.push('test_version_id')
    }
    for (const field of ids) {
        const value = draft[field]
        if (value) {
            if (!isTestUUID(value)) {
                invalid(field, 'Выберите запись из справочника')
            }
            filters[field] = value
        }
    }

    const outcomes = getOutcomeLabels()
    const states = getValidityLabels()
    for (const [field, labels] of [['outcome', outcomes], ['validity', states]]) {
        const value = draft[field]
        if (value) {
            if (typeof value !== 'string' || !Object.hasOwn(labels, value)) {
                invalid(field, 'Выберите значение из списка')
            }
            filters[field] = value
        }
    }

    for (const field of ['finished_from', 'finished_to']) {
        if (draft[field]) {
            filters[field] = parseAssignmentDate(draft[field], field)
        }
    }
    const { finished_from, finished_to } = filters
    if (finished_from && finished_to && isEarlier(finished_to, finished_from)) {
        invalid('finished_to', 'Конец периода раньше начала')
    }
    return filters
}
