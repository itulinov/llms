import React from "react"
import styles from './Option.module.css'

export default function Option({ row, pairs, value }) {
    const used = pairs.some(pair => pair.right_id === row.id)
    const disabled = used && value !== row.id

    return (
        <option className={styles.option} value={row.id} disabled={disabled}>
            {row.text}
        </option>
    )
}
