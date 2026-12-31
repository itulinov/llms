import React from "react"
import Button from '../../Button'
import Input from '../../Input'
import FilterButton from './FilterButton'
import styles from './RecordToolbar.module.css'

export default function RecordToolbar({ model }) {
    const { state, params, open, fallbackFocus, openBulk } = model
    const { readOnly, hasFilters } = model
    const { q } = state
    const assignments = model.entity === 'test-assignments'
    const className = hasFilters ? styles.filterable : styles.root
    const searchRef = readOnly ? fallbackFocus : undefined
    const add = !readOnly && (
        <Button className={styles.create} ref={fallbackFocus} onClick={create}>
            <span className={styles.plus} aria-hidden="true">+</span>
            <span>Новая запись</span>
        </Button>
    )
    const bulk = assignments && (
        <Button className={styles.create} onClick={openBulk}
            aria-haspopup="dialog">
            Массовое назначение
        </Button>
    )

    function search(event) {
        params({ q: event.target.value })
    }

    function create(event) {
        open(null, event)
    }

    return (
        <header className={className}>
            <label className={styles.search}>
                <Input
                    ref={searchRef}
                    className={styles.input}
                    aria-label="Поиск"
                    placeholder="Поиск"
                    value={q}
                    onChange={search}
                />
            </label>
            <FilterButton model={model} />
            {add}
            {bulk}
        </header>
    )
}
