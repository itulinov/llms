import { useLayoutEffect, useRef, useState } from 'react'
import { focusAfterRemoval, getListPath } from '../helpers.js'
import { useInfiniteList } from '../../useInfiniteList.js'

export function useRelatedTable(links, options) {
    const { entity, scope, revision, onUnauthorized } = links
    const { title, fields, getFilters, parse, getPageInfo } = options
    const [state, setState] = useState({ q: '', filters: {} })
    const [selected, setSelected] = useState(null)
    const scroll = useRef({})
    const origin = useRef(null)
    const search = useRef(null)
    const entities = { [entity]: title }
    const columns = { [entity]: fields }
    const filters = getFilters({ ...state.filters, ...scope })
    const path = getListPath(entity, { filters, q: state.q })
    const delay = state.q ? 300 : 0
    const result = useInfiniteList(path, {
        revision, delay, onUnauthorized, parse, getPageInfo
    })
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
    return { title, table, canOpen, search, changeQuery, changeFilters, update }
}
