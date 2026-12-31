import React from "react"
import styles from './RecipientOption.module.css'

export default function RecipientOption({ option, checked, toggle }) {
    const selected = checked.has(option.id)
    const change = () => toggle(option)
    return (
        <label className={styles.option}>
            <input type="checkbox" checked={selected} onChange={change} />
            {option.label}
        </label>
    )
}
