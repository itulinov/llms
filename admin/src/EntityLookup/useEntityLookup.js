import { useState, useEffect, useId } from 'react'
import { structureApi } from '../structure-api'

export function useEntityLookup(props) {
    const { path, value, disabled = false } = props
    const id = useId()
    const [q, setQ] = useState(''),
        [offset, setOffset] = useState(0),
        [data, setData] = useState({ items: [], total: 0 }),
        [error, setError] = useState(''),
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
    useEffect(() => {
        let live = true
        if (!path || disabled) return
        structureApi(
            path +
                (path.includes('?') ? '&' : '?') +
                'q=' +
                encodeURIComponent(q) +
                '&limit=25&offset=' +
                offset
        )
            .then((d) => {
                if (live) {
                    setData(d)
                    setError('')
                }
            })
            .catch(() => {
                if (live) setError('Не удалось загрузить варианты')
            })
        return () => {
            live = false
        }
    }, [path, q, offset, disabled])
    return { q, setQ, setOffset, id, data, selected, offset, error }
}
