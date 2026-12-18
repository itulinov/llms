import React, { useId, useRef } from 'react'
import Button from '../Button'
import styles from './CardActions.module.css'

export default function CardActions({ disabled, onSelect, children }) {
    const trigger = useRef(null)
    const menuId = useId()

    function positionMenu(event) {
        const menu = event.currentTarget
        if (!menu.matches(':popover-open')) return
        const rect = trigger.current.getBoundingClientRect()
        menu.style.left = Math.max(0, Math.min(rect.left, innerWidth - menu.offsetWidth)) + 'px'
        menu.style.top = rect.bottom + 'px'
        menu.querySelector('button').focus()
    }

    function open(event) {
        event.currentTarget.parentElement.hidePopover()
        trigger.current.focus()
        onSelect()
    }

    return (
        <>
            <Button type="button" ref={trigger} disabled={disabled} className={styles.trigger}
                aria-label="Дополнительные действия" title="Дополнительные действия"
                aria-haspopup="menu" popoverTarget={menuId}>…</Button>
            <div id={menuId} popover="auto" role="menu" onToggle={positionMenu} className={styles.menu}>
                <Button type="button" role="menuitem" onClick={open}>{children}</Button>
            </div>
        </>
    )
}
