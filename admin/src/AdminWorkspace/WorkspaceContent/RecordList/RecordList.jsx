import React from "react"
import Button from '../../../Button'
import AssignmentFilters from '../../../TestAssignments/AssignmentFilters'
import ResultFilters from '../../../TestResults/ResultFilters'
import RecordToolbar from '../../RecordToolbar'
import RecordTable from '../../RecordTable'
import styles from './RecordList.module.css'

export default function RecordList({ model }) {
    const { result, selected, open } = model
    const results = model.entity === 'test-results'
    const Filters = results ? ResultFilters : AssignmentFilters
    const canOpen = selected && result.items.some((row) => row.id === selected)

    function openSelected(event) {
        open(selected, event)
    }

    const empty = !result.busy && !result.items.length && !result.error
    const emptyMessage = empty ? <p>Записей не найдено.</p> : null
    const touchButton = canOpen ? (
        <Button className={styles.touchOpen} onClick={openSelected}>
            Открыть выбранную запись
        </Button>
    ) : null

    return (
        <>
            <RecordToolbar model={model} />
            <Filters model={model} />
            <RecordTable model={model} />
            {emptyMessage}
            {touchButton}
        </>
    )
}
