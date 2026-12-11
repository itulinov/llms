import React from 'react'
import Button from '../../Button'

import styles from './RecordToolbar.module.css'
export default function RecordToolbar({ model }) {
    const { entities, entity, createButton, open, result } = model
    return (
        <header className={styles.root}>
            <h1 className={styles.title}>{entities[entity]}</h1>
            <Button ref={createButton} onClick={(e) => open(null, e)}>
                Новая запись
            </Button>
            <p>Всего: {result.total}</p>
        </header>
    )
}
