import { useId, useRef, useState } from 'react'

export function useRelationPicker({ id, onChange, lookup, hint }) {
    const hintId = useId()
    const [picking, setPicking] = useState(false)
    const trigger = useRef(null)
    const menu = useRef(null)

    function clear() {
        menu.current.hidePopover()
        onChange(null)
        trigger.current.focus()
    }

    function showMenu(event) {
        event.preventDefault()
        const popup = menu.current
        const rect = event.currentTarget.getBoundingClientRect()
        const keyboard = event.type === 'keydown' ||
            (!event.clientX && !event.clientY)
        const x = keyboard ? rect.left : event.clientX
        const y = keyboard ? rect.bottom : event.clientY
        popup.showPopover()
        const left = Math.min(x, innerWidth - popup.offsetWidth)
        const top = Math.min(y, innerHeight - popup.offsetHeight)
        popup.style.left = Math.max(0, left) + 'px'
        popup.style.top = Math.max(0, top) + 'px'
        popup.querySelector('button').focus()
    }

    function menuKey(event) {
        const key = event.key
        if (key === 'ContextMenu' || (event.shiftKey && key === 'F10')) {
            showMenu(event)
        }
    }

    function close() {
        setPicking(false)
        trigger.current.focus()
    }

    function choose(item, info) {
        close()
        if (lookup?.reselect) {
            onChange(item, info)
            return
        }
        if (item.id !== id) {
            onChange(item)
        }
    }

    const open = () => setPicking(true)
    const context = id ? { onContextMenu: showMenu, onKeyDown: menuKey } : {}
    const description = hint ? hintId : undefined
    return {
        picking, trigger, menu, clear, choose, open, close,
        hintId, description, context
    }
}
