import { useInfiniteList } from '../useInfiniteList'
import { useState, useEffect, useId } from 'react'
import { structureApi } from '../structure-api'

export function useEntityLookup(props) {
    const { path, value, disabled = false } = props
    const id = useId()
    const [q, setQ] = useState(''),
        [selected, setSelected] = useState(null)
    useEffect(() => {
        let live = true
        if (value && path)
            structureApi(path.split('?')[0] + '/' + value)
                .then((d) => {
                    if (live) setSelected(d)
                })
                .catch(() => {})
        else setSelected(null)
        return () => {
            live = false
        }
    }, [value, path])
    const query = path + (path.includes('?') ? '&' : '?') + new URLSearchParams({ q })
    const data = useInfiniteList(path && !disabled ? query : null, { delay: q ? 300 : 0 })
    return { q, setQ, id, data, selected }
}
