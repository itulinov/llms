import React from "react"
import styles from './Option.module.css'

export default function Option({ item }) {
    const { text, chosen, expected, mark } = item
    return (
        <li className={styles.option} data-chosen={chosen}
            data-expected={expected}>
            <span>{text}</span>
            <strong>{mark}</strong>
        </li>
    )
}
