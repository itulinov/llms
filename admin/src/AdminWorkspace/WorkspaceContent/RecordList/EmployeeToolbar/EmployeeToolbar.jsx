import React from 'react'
import Button from '../../../../Button'
import Input from '../../../../Input'
import styles from './EmployeeToolbar.module.css'

export default function EmployeeToolbar({ model }) {
    const { state, params, open, createButton } = model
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
                    className={styles.input}
                    aria-label="Поиск"
                    value={q}
                    onChange={search}
                />
                <span className={styles.icon} aria-hidden="true" />
            </label>
            <Button className={styles.create} ref={createButton} onClick={create}>
                <span className={styles.plus} aria-hidden="true">
                    +
                </span>
                Новая запись
            </Button>
        </header>
    )
}
