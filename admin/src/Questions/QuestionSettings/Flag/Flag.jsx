import React from "react"
import styles from './Flag.module.css'

export default function Flag({ name, label, group, values, updateData }) {
    const checked = values[name]

    function change(event) {
        const next = { ...values, [name]: event.target.checked }
        updateData({ [group]: next })
    }

    return (
        <label className={styles.flag}>
            <input type="checkbox" name={name} checked={checked}
                onChange={change} />
            {label}
        </label>
    )
}
