import React from 'react'
import Input from '../../../Input'
import styles from './EmployeeField.module.css'

export default function EmployeeField({
    card,
    name,
    label,
    update,
    type = 'text',
    required
}) {
    const value = card[name] ?? ''

    function change(event) {
        update(name, event.target.value)
    }

    return (
        <label className={styles.root}>
            {label}
            <Input
                className={styles.input}
                type={type}
                required={required}
                value={value}
                onChange={change}
            />
        </label>
    )
}
