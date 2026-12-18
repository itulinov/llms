import React, { useId, useState } from 'react'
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
    requiredHint = false,
    hint,
    error
}) {
    const errorId = useId()
    const [showRequired, setShowRequired] = useState(false)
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

    const message = requiredHint && showRequired && !value.trim() ? 'Поле должно быть заполнено' : hint
    const description = message || error ? errorId : undefined

    function invalid(event) {
        event.preventDefault()
        setShowRequired(true)
    }

    const className = wide ? styles.wide : styles.root
    const withHint = requiredHint || hint !== undefined
    const field = (
        <label className={withHint ? undefined : className}>
            {label}
            <Input
                aria-label={label}
                aria-invalid={Boolean(description)}
                aria-describedby={description}
                className={styles.input}
                type={type}
                autoComplete={type === 'password' ? 'new-password' : undefined}
                required={required}
                pattern={requiredHint ? String.raw`.*\S.*` : undefined}
                onInvalid={requiredHint ? invalid : undefined}
                value={value}
                onChange={change}
            />
            {!message && <CardMessage id={errorId} error={error} />}
        </label>
    )
    if (!withHint) return field

    return (
        <div className={className}>
            {field}
            {message && <FieldHint id={errorId} label={label} message={message} below={type !== 'password'} />}
        </div>
    )
}

export function FieldHint({ id, label, message, below }) {
    return (
        <>
            <button className={styles.indicator} type="button" aria-label={'Ошибка в поле «' + label + '»'}
                aria-describedby={id} onClick={event => event.currentTarget.focus()}>
                <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"
                    fill="none" stroke="currentColor" strokeWidth="1.5">
                    <circle cx="8" cy="8" r="7" />
                    <path d="M5.5 5.5L10.5 10.5M10.5 5.5L5.5 10.5" strokeLinecap="round" />
                </svg>
            </button>
            <span id={id} role="tooltip" className={below ? styles.below : styles.hint}>{message}</span>
        </>
    )
}
