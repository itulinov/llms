import React from 'react'
import Button from '../../../Button'
import RecordToolbar from '../../RecordToolbar'
import RecordTable from '../../RecordTable'
import Pagination from '../../Pagination'
import styles from './RecordList.module.css'

export default function RecordList({ model }) {
    const { error, busy, result, selected, open } = model
    const canOpen = selected && result.items.some((row) => row.id === selected)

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

    return (
        <>
            <RecordToolbar model={model} />
            {notice}
            {loading}
            <RecordTable model={model} />
            {emptyMessage}
            {touchButton}
            <Pagination model={model} />
        </>
    )
}
