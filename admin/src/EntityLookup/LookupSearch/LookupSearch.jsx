import React from 'react'
import Input from '../../Input'
import styles from './LookupSearch.module.css'

export default function LookupSearch({ label, q, setQ }) {
    return (
        <label className={styles.root}>
            <Input
                aria-label={'Поиск: ' + label}
                placeholder="Поиск"
                value={q}
                onChange={(e) => {
                    setQ(e.target.value)
                }}
            />
        </label>
    )
}
