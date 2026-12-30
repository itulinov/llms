import { useLayoutEffect, useRef, useState } from 'react'
import { useEntityLookup } from './useEntityLookup'

export function useObjectPicker(props) {
    const { value, isAvailable, onChoose, onClose } = props
    const dialog = useRef(null)
    const search = useRef(null)
    const body = useRef(null)
    const { q, setQ, data, selected } = useEntityLookup(props)
    const [choice, setChoice] = useState(value || null)
    const rows = [...data.items]
    if (!q && selected && selected.id === value &&
        (!isAvailable || isAvailable(selected)) &&
        !rows.some(item => item.id === value)) {
        rows.unshift(selected)
    }
    const index = rows.findIndex(item => item.id === choice)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        search.current?.focus()
        return () => node.close()
    }, [])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        onClose()
    }

    function change(event) {
        setQ(event.target.value)
        setChoice(value || null)
    }

    function choose(item) {
        if (item) {
            onChoose(item, data.info)
        }
    }

    function navigate(event) {
        if (event.isComposing || event.target.closest('button')) {
            return
        }
        if (event.key === 'Enter') {
            event.preventDefault()
            choose(rows[index] ?? (q ? rows[0] : null))
            return
        }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') {
            return
        }
        event.preventDefault()
        if (!rows.length) {
            return
        }
        const next = event.key === 'ArrowDown'
            ? Math.min(index + 1, rows.length - 1)
            : Math.max(index - 1, 0)
        setChoice(rows[next].id)
        body.current.rows[next].focus()
    }

    const options = rows.map((item, i) => {
        const select = () => setChoice(item.id)
        const apply = () => choose(item)
        const tabIndex = i === Math.max(index, 0) ? 0 : -1
        return { item, selected: i === index, tabIndex, select, apply }
    })
    const apply = () => choose(rows[index])
    return {
        dialog, search, body, data, options, q, change, navigate, cancel,
        apply, disabled: index < 0
    }
}
