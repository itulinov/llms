import { useLayoutEffect, useRef, useState } from 'react'
import { focusAfterRemoval, getListPath } from '../../AdminWorkspace/helpers.js'
import { useInfiniteList } from '../../useInfiniteList.js'
import { getAssignmentFilters } from '../AssignmentFilters/helpers.js'
import { getAssignmentColumns } from '../helpers.js'

export function useRelatedAssignments(links) {
    const { scope, revision, onUnauthorized } = links
    const [state, setState] = useState({ q: '', filters: {} })
    const [selected, setSelected] = useState(null)
    const scroll = useRef({})
    const origin = useRef(null)
    const search = useRef(null)
    const entity = 'test-assignments'
    const entities = { [entity]: 'Связанные назначения' }
    const fields = getAssignmentColumns(scope.collaborator_id)
    const columns = { [entity]: fields }
    const filters = getAssignmentFilters({ ...state.filters, ...scope })
    const path = getListPath(entity, { filters, q: state.q })
    const delay = state.q ? 300 : 0
    const result = useInfiniteList(path, { revision, delay, onUnauthorized })
    const canOpen = result.items.some(row => row.id === selected)

    useLayoutEffect(() => {
        if (result.busy || result.error) {
            return
        }
        if (selected && !canOpen) {
            setSelected(null)
        }
        focusAfterRemoval(origin.current, search.current)
        origin.current = null
    }, [result.items, result.busy, result.error, selected, canOpen])

    function open(id, event) {
        origin.current = event.currentTarget
        links.open(id, origin.current)
    }

    function change(next) {
        scroll.current = {}
        setSelected(null)
        setState(next)
    }

    function changeQuery(event) {
        change({ ...state, q: event.target.value })
    }

    function changeFilters(values) {
        const filters = { ...state.filters, ...values }
        change({ ...state, filters })
    }

    const update = (key, value) => changeFilters({ [key]: value })
    const table = {
        entity, entities, columns, scroll, result, state,
        selected, setSelected, open
    }
    return { table, canOpen, search, changeQuery, changeFilters, update }
}
