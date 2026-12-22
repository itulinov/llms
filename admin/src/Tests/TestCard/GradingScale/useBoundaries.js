import { useLayoutEffect, useRef } from 'react'

export function useBoundaries(scale, updateData) {
    const { boundaries } = scale
    const editor = useRef(null)
    const focus = useRef(null)

    useLayoutEffect(() => {
        if (focus.current) {
            const target = editor.current.querySelector(focus.current)
            target?.focus()
            focus.current = null
        }
    }, [boundaries])

    function update(rows) {
        updateData({ grading_scale: { ...scale, boundaries: rows } })
    }

    function add() {
        const percent = boundaries.length ? '' : '0'
        const field = boundaries.length ? 'percent' : 'grade'
        focus.current = 'tbody tr:last-child input[name$=".' + field + '"]'
        update([...boundaries, { percent, grade: '' }])
    }

    function edit(index, key, value) {
        const rows = [...boundaries]
        rows[index] = { ...rows[index], [key]: value }
        update(rows)
    }

    function remove(index) {
        const rows = boundaries.filter((row, i) => i !== index)
        const position = Math.min(index + 1, rows.length)
        const empty = scale.enabled
            ? '[data-field="boundaries"]'
            : 'input[name="enabled"]'
        focus.current = position
            ? 'tbody tr:nth-child(' + position + ') button'
            : empty
        update(rows)
    }

    return { editor, add, edit, remove }
}
