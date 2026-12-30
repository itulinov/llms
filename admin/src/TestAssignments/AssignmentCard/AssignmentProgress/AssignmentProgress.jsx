import React from "react"
import RecordFields from '../RecordFields'
import { getProgressFields } from '../helpers'
import styles from './AssignmentProgress.module.css'

export default function AssignmentProgress({ saved }) {
    const fields = getProgressFields(saved)

    return (
        <section className={styles.progress} aria-label="Прохождение">
            <RecordFields fields={fields} />
        </section>
    )
}
