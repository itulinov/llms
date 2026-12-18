import React from 'react'
import styles from './Assignments.module.css'

export default function PositionLink({ id, name, onOpen }) {
    if (!id || !onOpen) return name || '—'
    return (
        <button type="button" className={styles.positionLink} aria-haspopup="dialog"
            onClick={event => onOpen(id, event.currentTarget)}>
            {name || 'Открыть должность'}
        </button>
    )
}
