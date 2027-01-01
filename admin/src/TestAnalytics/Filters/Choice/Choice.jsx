import React from "react"
import Select from '../../../Select'
import styles from './Choice.module.css'

export default function Choice({ field, update, control }) {
    const { name, label, labels, value } = field
    const entries = Object.entries(labels)
    const options = entries.map(([code, text]) => (
        <option key={code} value={code}>{text}</option>
    ))
    const change = event => update(name, event.target.value)

    return (
        <label className={styles.field}>
            {label}
            <Select ref={control} aria-label={label} name={name}
                value={value} onChange={change}>
                {options}
            </Select>
        </label>
    )
}
