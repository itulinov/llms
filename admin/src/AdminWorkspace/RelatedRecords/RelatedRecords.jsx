import React from "react"
import Button from '../../Button'
import Input from '../../Input'
import RecordTable from '../RecordTable'
import styles from './RelatedRecords.module.css'

export default function RelatedRecords(props) {
    const { model, placeholder, empty, autoFocus, filterClass, children } = props
    const { title, table, canOpen, search, changeQuery } = model
    const { state, selected, open, result } = table
    const openSelected = event => open(selected, event)
    const hideEmpty = result.busy || Boolean(result.error) || result.total > 0
    const disabled = !canOpen
    const filters = styles.filters + ' ' + filterClass

    function preventSave(event) {
        if (event.key === 'Enter') {
            event.preventDefault()
        }
    }

    return (
        <section className={styles.root} aria-label={title}>
            <div className={filters}>
                <Input type="search" ref={search} autoFocus={autoFocus}
                    aria-label={placeholder} placeholder={placeholder}
                    value={state.q}
                    onChange={changeQuery} onKeyDown={preventSave} />
                {children}
            </div>
            <RecordTable model={table} />
            <p hidden={hideEmpty}>{empty}</p>
            <Button type="button" className={styles.touch} onClick={openSelected}
                disabled={disabled}>
                Открыть выбранную запись
            </Button>
        </section>
    )
}
