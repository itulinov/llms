import {
    useRelatedLinks
} from '../../AdminWorkspace/RelatedRecords/useRelatedLinks.js'
import {
    useRelatedTable
} from '../../AdminWorkspace/RelatedRecords/useRelatedTable.js'
import { parseTestJSON } from '../../Tests/numbers.js'
import { getResultColumns } from '../helpers.js'
import { getResultFilters } from '../ResultFilters/helpers.js'
import { getResultPageInfo } from '../resultResponse.js'

export function useResultLinks(props, scope) {
    return useRelatedLinks('test-results', props, scope)
}

export function useRelatedResults(links) {
    const fields = getResultColumns(links.scope.collaborator_id)
    return useRelatedTable(links, {
        title: 'Связанные результаты', fields, getFilters: getResultFilters,
        parse: parseTestJSON, getPageInfo: getResultPageInfo
    })
}
