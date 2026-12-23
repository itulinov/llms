import React from "react"
import Metric from './Metric'
import { getSummaryFields } from './helpers'
import styles from './Summary.module.css'

export default function Summary({ summary }) {
    const section = summary.count === undefined
    const label = section ? 'Сводка по разделу' : 'Сводка по тесту'
    const fields = getSummaryFields(summary)
    const warnings = summary.warnings.join('\n')
    const hideWarning = !warnings

    return (
        <div className={styles.summary} role="group" aria-label={label}>
            <h3 hidden={section}>Текущий состав теста</h3>
            <dl className={styles.fields}>
                {fields.map(([name, value]) => (
                    <Metric key={name} label={name} value={value} />
                ))}
            </dl>
            <div className={styles.warning} aria-live="polite"
                hidden={hideWarning}>{warnings}</div>
        </div>
    )
}
