import React, { useId } from 'react'
import CardMessage from '../CardMessage'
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
    externalErrorId,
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

    const description = error ? errorId : externalErrorId
    return (
        <label className={wide ? styles.wide : styles.root}>
            {label}
            <Input
                aria-label={label}
                aria-invalid={Boolean(description)}
                aria-describedby={description}
                className={styles.input}
                type={type}
                autoComplete={type === 'password' ? 'new-password' : undefined}
                required={required}
                value={value}
                onChange={change}
            />
            <CardMessage id={errorId} error={error} />
        </label>
    )
}
