import { useLayoutEffect, useRef, useState } from 'react'
import { useInfiniteList } from '../../../../useInfiniteList.js'
import {
    canSelectQuestion,
    getPlacedQuestions,
    toggleQuestion
} from '../../../structure.js'

export function useQuestionPicker(props) {
    const { sections, current, onUnauthorized, origin, choose, close } = props
    const dialog = useRef(null)
    const search = useRef(null)
    const [q, setQ] = useState('')
    const [selected, setSelected] = useState([])
    const path = 'tests/question-options?' + new URLSearchParams({ q })
    const list = useInfiniteList(path, { delay: q ? 300 : 0, onUnauthorized })
    const placed = getPlacedQuestions(sections)
    const options = list.items.filter(option => {
        return canSelectQuestion(placed, current, option)
    })
    const single = Boolean(current)
    const exchange = single && placed.has(selected[0]?.id)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        search.current.focus()
        return () => {
            node.close()
            origin.focus({ preventScroll: true })
        }
    }, [origin])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        close()
    }

    function toggle(option) {
        setSelected(previous => toggleQuestion(previous, option, single))
    }

    const apply = () => choose(selected)
    const change = event => setQ(event.target.value)
    const choices = { selected, single, placed, toggle }
    return {
        dialog, search, q, change, list, options, choices, exchange, apply, cancel
    }
}
