import React, { useRef } from 'react'
import { FieldHint } from './CardField'
import styles from './Relations.module.css'

export default function RelationField({ label, entity, id, value, empty = '—', onOpen, prefix, suffix, hint, hintId, onContextMenu, onKeyDown }) {
    const pointer = useRef(null)
    const active = Boolean(id && value && onOpen)

    function open(event) {
        onOpen(entity, id, event.currentTarget)
    }

    return (
        <div>
            <dt>{label}</dt>
            <dd className={active || prefix || suffix ? styles.interactive : undefined}
                aria-invalid={hint ? true : undefined}
                aria-describedby={hint ? hintId : undefined}
                onContextMenu={onContextMenu} onKeyDown={onKeyDown}>
                {prefix}
                {active ? (
                    <button
                        type="button"
                        title="Открыть карточку двойным щелчком"
                        onPointerDown={event => { pointer.current = event.pointerType }}
                        onClick={event => {
                            if (event.detail === 0 || pointer.current === 'touch') open(event)
                        }}
                        onDoubleClick={open}>
                        {value}
                    </button>
                ) : suffix ? <span className={styles.placeholder}>{value || empty}</span> : value || empty}
                {suffix}
                {hint && <FieldHint id={hintId} label={label} message={hint} below />}
            </dd>
        </div>
    )
}
