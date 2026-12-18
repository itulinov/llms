import React from 'react'
import styles from './WorkPath.module.css'

export default function WorkPath({ card, onOpen }) {
    if (!card.position_id) return null

    const items = [
        { entity: 'orgs', id: card.org_id, name: card.org_name },
        ...(card.subdivision_path ?? []).map(unit => ({ entity: 'subdivisions', ...unit })),
        { entity: 'positions', id: card.position_id, name: card.position_name }
    ].filter(item => item.id && item.name)

    return (
        <ol className={styles.path} aria-label="Штатное расписание">
            {items.map(({ entity, id, name }, index) => (
                <li key={entity + id}>
                    {index > 0 && <span aria-hidden="true">»</span>}
                    {onOpen ? (
                        <button type="button" aria-haspopup="dialog"
                            onClick={event => onOpen(entity, id, event.currentTarget)}>
                            {name}
                        </button>
                    ) : name}
                </li>
            ))}
        </ol>
    )
}
