import React, { useId } from 'react'
import DateField from './DateField'
import Input from '../../Input'
import styles from './CardField.module.css'

export default function CardField({
    card,
    name,
    label,
    update,
    type = 'text',
    required,
    wide,
    error
}) {
    const errorId = useId()
    const value = card[name] ?? ''

    function change(event) {
        update(name, event.target.value)
    }

    if (type === 'date') {
        return (
            <DateField
                label={label}
                value={value}
                required={required}
                onChange={(date) => update(name, date)}
            />
        )
    }

    const description = error ? errorId : undefined
    const notice = error ? (
        <span className={styles.error} id={errorId} role="alert">
            {error}
        </span>
    ) : null

    return (
        <label className={wide ? styles.wide : styles.root}>
            {label}
            <Input
                aria-label={label}
                aria-invalid={Boolean(error)}
                aria-describedby={description}
                className={styles.input}
                type={type}
                autoComplete={type === 'password' ? 'new-password' : undefined}
                required={required}
                value={value}
                onChange={change}
            />
            {notice}
        </label>
    )
}
