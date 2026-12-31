import React from "react"
import Button from '../../Button'
import CardHeader from '../../RecordCard/CardHeader'
import CardMessage from '../../RecordCard/CardMessage'
import RecordFields from '../../TestAssignments/AssignmentCard/RecordFields'
import { useTestResult } from '../useTestResult'
import { getResultSummaryFields } from '../helpers'
import styles from './ResultSummary.module.css'

export default function ResultSummary(props) {
    const { onClose } = props
    const { saved, error, reload } = useTestResult(props)
    const title = saved
        ? saved.test_name + ' — ' + saved.collaborator_fullname
        : 'Результат тестирования'
    const retry = error && <Button onClick={reload}>Повторить</Button>
    const message = !saved && (
        <CardMessage error={error} status="Загрузка результата…" />
    )
    const fields = saved && getResultSummaryFields(saved)
    const summary = fields && <RecordFields fields={fields} />

    return (
        <section className={styles.summary}>
            <CardHeader title={title} onClose={onClose} extraActions={retry}>
                {message}
            </CardHeader>
            {summary}
        </section>
    )
}
