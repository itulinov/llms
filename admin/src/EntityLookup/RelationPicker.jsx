import React, { useId, useRef, useState } from 'react'
import Button from '../Button'
import ObjectPicker from './ObjectPicker'
import RelationField from '../RecordCard/RelationField'
import styles from './RelationPicker.module.css'

export default function RelationPicker({ label, objectName, entity, path = entity, columns, isAvailable, id, name, onChange, onOpen, disabled = false, hint }) {
    const hintId = useId()
    const [picking, setPicking] = useState(false)
    const trigger = useRef(null)
    const menu = useRef(null)
    const filled = Boolean(id)

    function clear() {
        menu.current.hidePopover()
        onChange(null)
        trigger.current.focus()
    }

    function showMenu(event) {
        event.preventDefault()
        const popup = menu.current
        const rect = event.currentTarget.getBoundingClientRect()
        const keyboard = event.type === 'keydown' || (!event.clientX && !event.clientY)
        const x = keyboard ? rect.left : event.clientX
        const y = keyboard ? rect.bottom : event.clientY
        popup.showPopover()
        popup.style.left = Math.max(0, Math.min(x, innerWidth - popup.offsetWidth)) + 'px'
        popup.style.top = Math.max(0, Math.min(y, innerHeight - popup.offsetHeight)) + 'px'
        popup.querySelector('button').focus()
    }

    function menuKey(event) {
        if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) showMenu(event)
    }

    function choose(item) {
        if (item.id !== id) onChange(item)
        setPicking(false)
    }

    return (
        <div className={styles.root}>
            <dl className={styles.relation}>
                <RelationField
                    label={label}
                    entity={entity}
                    id={id}
                    value={name}
                    empty=""
                    hint={hint}
                    hintId={hintId}
                    prefix={filled && (
                        <Button type="button" className={styles.clear} title="Очистить"
                            aria-label={'Очистить ' + objectName} onClick={clear}>
                            <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                                <path d="M2 2L10 10M10 2L2 10" stroke="currentColor" strokeWidth="1.6" />
                            </svg>
                        </Button>
                    )}
                    onContextMenu={filled ? showMenu : undefined}
                    onKeyDown={filled ? menuKey : undefined}
                    onOpen={onOpen}
                />
            </dl>
            {filled && (
                <div ref={menu} popover="auto" role="menu" className={styles.menu}>
                    <Button type="button" role="menuitem" onClick={clear}>Очистить</Button>
                </div>
            )}
            <Button
                ref={trigger}
                disabled={disabled}
                aria-describedby={hint ? hintId : undefined}
                type="button"
                aria-label={'Выбрать ' + objectName}
                title={'Выбрать ' + objectName}
                aria-haspopup="dialog"
                onClick={() => setPicking(true)}>…</Button>
            {picking && (
                <ObjectPicker
                    label={label}
                    path={path}
                    value={id}
                    columns={columns}
                    isAvailable={isAvailable}
                    onChoose={choose}
                    onClose={() => setPicking(false)}
                />
            )}
        </div>
    )
}
