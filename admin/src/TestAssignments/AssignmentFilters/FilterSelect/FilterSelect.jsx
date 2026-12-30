import React from "react"
import Select from '../../../Select'
import styles from './FilterSelect.module.css'

export default function FilterSelect({ card, name, label, labels, update }) {
    const value = card[name] ?? ''
    const entries = Object.entries(labels)
    const options = entries.map(([code, title]) => (
        <option key={code} value={code}>{title}</option>
    ))

    function change(event) {
        update(name, event.target.value)
    }

    return (
        <label className={styles.field}>
            {label}
            <Select aria-label={label} name={name} value={value}
                onChange={change}>
                <option value="">Все</option>
                {options}
            </Select>
        </label>
    )
}
