import { useInfiniteList } from '../useInfiniteList.js'
import { useState, useEffect, useId } from 'react'
import { structureApi } from '../structure-api.js'

export function useEntityLookup(props) {
    const { path, value, disabled = false, lookup = {} } = props
    const { parse, getPageInfo, onUnauthorized, skipSelected } = lookup
    const id = useId()
    const [q, setQ] = useState('')
    const [selected, setSelected] = useState(null)
    useEffect(() => {
        let live = true
        if (value && path && !skipSelected) {
            const [entity] = path.split('?')
            structureApi(entity + '/' + value)
                .then(record => {
                    if (live) {
                        setSelected(record)
                    }
                })
                .catch(() => {})
        } else {
            setSelected(null)
        }
        return () => {
            live = false
        }
    }, [value, path, skipSelected])
    const query = new URLSearchParams({ q })
    const separator = path.includes('?') ? '&' : '?'
    const url = lookup.searchable === false ? path : path + separator + query
    const data = useInfiniteList(path && !disabled ? url : null, {
        delay: q ? 300 : 0, parse, getPageInfo, onUnauthorized
    })
    return { q, setQ, id, data, selected }
}
