import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import RecordToolbar from '../../RecordToolbar'
import RecordTable from '../../RecordTable'
import Pagination from '../../Pagination'
import styles from './RecordList.module.css'

export default function RecordList({ model }) {
    const { error, busy, result, state, selected, params, open } = model
    const empty = !busy && !result.items.length && !error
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
    const emptyMessage = empty ? <p>Записей не найдено.</p> : null
    const touchButton = canOpen ? (
        <Button className={styles.touchOpen} onClick={openSelected}>
            Открыть выбранную запись
        </Button>
    ) : null

    return (
        <>
            <RecordToolbar model={model} />
            {notice}
            {loading}
            <label className={styles.label}>
                Поиск
                <Input value={state.q} onChange={search} />
            </label>
            <RecordTable model={model} />
            {emptyMessage}
            {touchButton}
            <Pagination model={model} />
        </>
    )
}
