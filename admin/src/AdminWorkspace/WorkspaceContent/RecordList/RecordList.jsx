import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import RecordToolbar from '../../RecordToolbar'
import RecordTable from '../../RecordTable'
import EmployeeToolbar from './EmployeeToolbar'
import Pagination from '../../Pagination'
import styles from './RecordList.module.css'
export default function RecordList({ model }) {
    const { entity, error, busy, result, state, selected, params, open } = model
    const employees = entity === 'collaborators'
    const toolbar = employees ? (
        <EmployeeToolbar model={model} />
    ) : (
        <RecordToolbar model={model} />
    )
    const canOpen = selected && result.items.some((row) => row.id === selected)

    function search(event) {
        params({ q: event.target.value })
    }

    function openSelected(event) {
        open(selected, event)
    }

    const notice = error ? (
        <p role="alert" className={styles.error}>
            {error}
        </p>
    ) : null
    const loading = busy ? <p role="status">Загрузка…</p> : null
    const empty = !busy && !result.items.length && !error
    const emptyMessage = empty ? <p>Записей не найдено.</p> : null
    const touchButton = canOpen ? (
        <Button className={styles.touchOpen} onClick={openSelected}>
            Открыть выбранную запись
        </Button>
    ) : null

    const searchField = employees ? null : (
        <label className={styles.label}>
            Поиск
            <Input value={state.q} onChange={search} />
        </label>
    )

    return (
        <>
            {toolbar}
            {notice}
            {loading}
            {searchField}
            <RecordTable model={model} />
            {emptyMessage}
            {touchButton}
            <Pagination model={model} />
        </>
    )
}
