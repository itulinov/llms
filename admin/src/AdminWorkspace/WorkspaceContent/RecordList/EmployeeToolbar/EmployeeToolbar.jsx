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
                    placeholder="Поиск"
                    value={q}
                    onChange={search}
                />
            </label>
            <Button className={styles.create} ref={createButton} onClick={create}>
                <span className={styles.plus} aria-hidden="true">
                    +
                </span>
                <span>Новая запись</span>
            </Button>
        </header>
    )
}
