import React from "react"
import Score from '../Score'
import styles from './Attempt.module.css'

export default function Attempt({ row }) {
    const { label, result } = row
    if (!label) {
        return <Score result={result} />
    }

    return (
        <section className={styles.attempt} aria-label={label}>
            <h3>{label}</h3>
            <Score result={result} />
        </section>
    )
}
