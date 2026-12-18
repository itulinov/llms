import React, { useId } from 'react'
import { FieldHint } from '../../RecordCard/CardField'
import Input from '../../Input'
import styles from './LookupSearch.module.css'

export default function LookupSearch({ label, q, setQ, hint }) {
    const hintId = useId()
    return (
        <div className={styles.root}>
            <Input
                aria-label={'Поиск: ' + label}
                aria-invalid={Boolean(hint)}
                aria-describedby={hint ? hintId : undefined}
                placeholder="Поиск"
                value={q}
                onChange={(e) => {
                    setQ(e.target.value)
                }}
            />
            {hint && <FieldHint id={hintId} label={label} message={hint} below />}
        </div>
    )
}
