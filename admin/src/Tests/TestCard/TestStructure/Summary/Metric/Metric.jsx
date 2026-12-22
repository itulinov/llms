import React from "react"
import styles from './Metric.module.css'

export default function Metric({ label, value }) {
    return (
        <div className={styles.metric}>
            <dt>{label}</dt>
            <dd>{value}</dd>
        </div>
    )
}
