import { useLayoutEffect, useRef } from 'react'
import { editPlacement, movePlacement } from '../../structure.js'
import { getSectionName } from '../../sections.js'

export function useStructure(model) {
    const { card, editSection, update, openQuestion, openPicker } = model
    const { sections } = card
    const root = useRef(null)
    const focus = useRef(null)

    useLayoutEffect(() => {
        if (focus.current) {
            const target = root.current.querySelector(focus.current)
            target?.focus()
            focus.current = null
        }
    }, [sections])

    function edit(section, id, fields) {
        const items = editPlacement(section, id, fields)
        if (!fields) {
            const index = section.items.findIndex(row => row.id === id)
            const next = items[index] ?? items[index - 1]
            focus.current = next
                ? '[data-placement="' + next.id + '"]'
                : '[data-add="' + section.id + '"]'
        }
        editSection(section.id, { items })
    }

    function move(params) {
        const next = movePlacement(sections, params)
        if (next !== sections) {
            focus.current = '[data-placement="' + params.id + '"]'
            update('sections', next)
        }
    }

    const destinations = sections.map((section, index) => {
        const name = getSectionName(section)
        const label = (index + 1) + '. ' + name
        return { id: section.id, label }
    })
    const actions = { openQuestion, openPicker, edit, move, destinations }
    return { root, actions }
}
