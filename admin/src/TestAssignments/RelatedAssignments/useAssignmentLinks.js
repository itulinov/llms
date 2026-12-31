import {
    useRelatedLinks
} from '../../AdminWorkspace/RelatedRecords/useRelatedLinks.js'

export function useAssignmentLinks(props, scope) {
    return useRelatedLinks('test-assignments', props, scope)
}
