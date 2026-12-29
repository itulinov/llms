import React from "react"
import styles from './Option.module.css'

export default function Option({ row, used, value }) {
    const disabled = value !== row.id && used.has(row.id)

    return (
        <option className={styles.option} value={row.id} disabled={disabled}>
            {row.text}
        </option>
    )
}
