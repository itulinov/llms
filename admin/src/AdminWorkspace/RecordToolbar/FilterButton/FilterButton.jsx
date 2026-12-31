import React from "react"
import Button from '../../../Button'
import styles from './FilterButton.module.css'

export default function FilterButton({ model }) {
    const { state, updateState } = model
    if (model.entity !== 'test-assignments') {
        return null
    }
    const { filtersOpen = false, filters = {} } = state
    const fields = Object.keys(filters)
    const count = fields.length
    const label = count ? 'Фильтры (' + count + ')' : 'Фильтры'
    const description = count ? 'Применено фильтров ' + count : undefined

    function toggle() {
        updateState({
            filtersOpen: !filtersOpen, filterDraft: null, filterError: null
        })
    }

    return (
        <Button className={styles.toggle} onClick={toggle}
            aria-expanded={filtersOpen} aria-label="Фильтры"
            aria-description={description}>
            {label}
        </Button>
    )
}
