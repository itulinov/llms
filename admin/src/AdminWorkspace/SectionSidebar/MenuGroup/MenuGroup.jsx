import React from "react"
import Button from '../../../Button'
import styles from './MenuGroup.module.css'

export default function MenuGroup({ ids, entities, entity, setEntity }) {
    const items = ids.map(id => ({
        id,
        title: entities[id],
        current: id === entity ? 'page' : undefined,
        select: () => setEntity(id)
    }))

    return (
        <div className={styles.root}>
            {items.map(item => (
                <Button
                    key={item.id}
                    aria-current={item.current}
                    onClick={item.select}>
                    {item.title}
                </Button>
            ))}
        </div>
    )
}
