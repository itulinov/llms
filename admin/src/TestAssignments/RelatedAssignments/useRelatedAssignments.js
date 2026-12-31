import {
    useRelatedTable
} from '../../AdminWorkspace/RelatedRecords/useRelatedTable.js'
import { getAssignmentFilters } from '../AssignmentFilters/helpers.js'
import { getAssignmentColumns } from '../helpers.js'

export function useRelatedAssignments(links) {
    const fields = getAssignmentColumns(links.scope.collaborator_id)
    return useRelatedTable(links, {
        title: 'Связанные назначения', fields, getFilters: getAssignmentFilters
    })
}
