import React, { useRef, useState } from 'react'
import Button from '../../../Button'
import ObjectPicker from '../../../EntityLookup/ObjectPicker'
import RelationField from '../../../RecordCard/RelationField'
import { statusLabels } from '../../helpers'
import styles from './PositionCommonField.module.css'

export default function PositionCommonField({ value, onChange, onOpen }) {
    const [picking, setPicking] = useState(false)
    const trigger = useRef(null)
    const menu = useRef(null)
    const filled = Boolean(value.position_common_id)

    function clear() {
        menu.current.hidePopover()
        onChange({ position_common_id: null, position_common_name: null })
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
        const id = item.id
        if (id !== (value.position_common_id || null)) {
            onChange({ position_common_id: id, position_common_name: item.name })
        }
        setPicking(false)
    }

    return (
        <div className={styles.root}>
            <dl className={styles.relation}>
                <RelationField
                    label="Типовая должность"
                    entity="position_commons"
                    id={value.position_common_id}
                    value={value.position_common_name}
                    empty=""
                    prefix={filled && (
                        <Button type="button" className={styles.clear} title="Очистить"
                            aria-label="Очистить типовую должность" onClick={clear}>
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
                type="button"
                aria-label="Выбрать типовую должность"
                title="Выбрать типовую должность"
                aria-haspopup="dialog"
                onClick={() => setPicking(true)}>…</Button>
            {picking && (
                <ObjectPicker
                    label="Типовая должность"
                    path="position_commons"
                    value={value.position_common_id}
                    statusLabels={statusLabels}
                    onChoose={choose}
                    onClose={() => setPicking(false)}
                />
            )}
        </div>
    )
}
