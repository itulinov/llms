import React from 'react'
import Input from '../../Input'
import styles from './LookupSearch.module.css'

export default function LookupSearch({ label, q, setQ, setOffset }) {
    return (
        <label className={styles.root}>
            Поиск: {label}
            <Input
                value={q}
                onChange={(e) => {
                    setQ(e.target.value)
                    setOffset(0)
                }}
            />
        </label>
    )
}
