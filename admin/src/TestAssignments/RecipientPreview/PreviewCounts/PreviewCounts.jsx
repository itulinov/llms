import React from "react"
import { getCountLabels } from '../helpers'
import styles from './PreviewCounts.module.css'

export default function PreviewCounts({ counts }) {
    const labels = getCountLabels()
    const keys = Object.keys(labels)
    const items = keys.map(key => (
        <div key={key}>
            <dt>{labels[key]}</dt>
            <dd>{counts[key]}</dd>
        </div>
    ))
    return (
        <dl className={styles.counts} aria-label="Итоги расчёта">
            {items}
        </dl>
    )
}
