import React from "react"
import RecordFields from '../../RecordFields'
import { getHistoryFields, getScheduleFields } from '../../helpers'
import styles from './HistoryEntry.module.css'

export default function HistoryEntry({ row, onOpen }) {
    const fields = getHistoryFields(row)
    const changes = []
    if (row.before) {
        const fields = getScheduleFields(row.before)
        changes.push({ title: 'Прежние параметры', fields })
    }
    if (row.after) {
        const fields = getScheduleFields(row.after)
        changes.push({ title: 'Новые параметры', fields })
    }
    const periods = changes.map(item => (
        <div className={styles.period} key={item.title}>
            <h3>{item.title}</h3>
            <RecordFields fields={item.fields} />
        </div>
    ))

    return (
        <article className={styles.entry}>
            <RecordFields fields={fields} onOpen={onOpen} />
            {periods}
        </article>
    )
}
