import React from "react"
import styles from './Flag.module.css'

export default function Flag({ group, name, label, data, updateData }) {
    const values = data[group]

    function change(event) {
        updateData({ [group]: { ...values, [name]: event.target.checked } })
    }

    return (
        <label className={styles.flag}>
            <input type="checkbox" name={name} checked={values[name]}
                onChange={change} />
            {label}
        </label>
    )
}
