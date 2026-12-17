import React, { useRef } from 'react'
import styles from './Relations.module.css'

export default function RelationField({ label, entity, id, value, empty = '—', onOpen }) {
    const pointer = useRef(null)
    const active = Boolean(id && value && onOpen)

    function open(event) {
        onOpen(entity, id, event.currentTarget)
    }

    return (
        <div>
            <dt>{label}</dt>
            <dd className={active ? styles.interactive : undefined}>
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
                ) : value || empty}
            </dd>
        </div>
    )
}
