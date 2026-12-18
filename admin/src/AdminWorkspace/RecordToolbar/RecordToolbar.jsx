import React from 'react'
import Button from '../../Button'
import Input from '../../Input'
import styles from './RecordToolbar.module.css'

export default function RecordToolbar({ model }) {
    const { state, params, open, fallbackFocus, entity } = model
    const readOnly = entity === 'accounts'
    const { q } = state

    function search(event) {
        params({ q: event.target.value })
    }

    function create(event) {
        open(null, event)
    }

    return (
        <header className={styles.root}>
            <label className={styles.search}>
                <Input
                    ref={readOnly ? fallbackFocus : undefined}
                    className={styles.input}
                    aria-label="Поиск"
                    placeholder="Поиск"
                    value={q}
                    onChange={search}
                />
            </label>
            {!readOnly && (
                <Button className={styles.create} ref={fallbackFocus} onClick={create}>
                    <span className={styles.plus} aria-hidden="true">
                        +
                    </span>
                    <span>Новая запись</span>
                </Button>
            )}
        </header>
    )
}
