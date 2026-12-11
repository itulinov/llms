import React from 'react'
import Button from '../Button'
import styles from './EntityLookup.module.css'
import LookupSearch from './LookupSearch'
import LookupOptions from './LookupOptions'
import { useEntityLookup } from './useEntityLookup'
export default function EntityLookup(props) {
    const { label, path, value, onChange, disabled = false } = props
    const { q, setQ, setOffset, id, data, selected, offset, error } =
        useEntityLookup(props)
    return (
        <fieldset className={styles.root} disabled={disabled}>
            <legend>{label}</legend>
            {!disabled && (
                <LookupSearch
                    label={label}
                    q={q}
                    setQ={setQ}
                    setOffset={setOffset}
                />
            )}
            <label className={styles.label} htmlFor={id}>
                {label}
            </label>
            <LookupOptions
                id={id}
                value={value}
                onChange={onChange}
                data={data}
                selected={selected}
            />
            {!disabled && (
                <>
                    <Button
                        type="button"
                        disabled={!offset}
                        onClick={() => setOffset(offset - 25)}>
                        Предыдущие варианты
                    </Button>
                    <Button
                        type="button"
                        disabled={offset + 25 >= data.total}
                        onClick={() => setOffset(offset + 25)}>
                        Следующие варианты
                    </Button>
                </>
            )}
            {error && <p role="alert">{error}</p>}
        </fieldset>
    )
}
