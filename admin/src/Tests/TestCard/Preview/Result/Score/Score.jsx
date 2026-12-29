import React from "react"
import Metric from '../../../TestStructure/Summary/Metric'
import { getOutcomeByStatus, getScoreFields } from '../helpers'
import styles from './Score.module.css'

export default function Score({ result, section = false }) {
    const outcome = getOutcomeByStatus(result.is_passed, section)
    const fields = getScoreFields(result)
    if (!outcome && !fields.length) {
        return null
    }
    const status = result.is_passed ? styles.passed : styles.failed

    return (
        <div className={styles.score}>
            <p className={status}>{outcome}</p>
            <dl>
                {fields.map(([name, value]) => (
                    <Metric key={name} label={name} value={value} />
                ))}
            </dl>
        </div>
    )
}
