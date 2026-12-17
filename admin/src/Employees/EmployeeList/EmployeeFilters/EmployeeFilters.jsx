import React from 'react'
import Input from '../../../Input'
import Select from '../../../Select'
import styles from './EmployeeFilters.module.css'

export default function EmployeeFilters({ model }) {
    const { q, setQ, status, setStatus } = model
    return (
        <>
            <label className={styles.label}>
                Поиск
                <Input
                    value={q}
                    onChange={(e) => {
                        setQ(e.target.value)
                    }}
                />
            </label>
            <label className={styles.label}>
                Статус
                <Select
                    value={status}
                    onChange={(e) => {
                        setStatus(e.target.value)
                    }}>
                    <option value="all">Все</option>
                    <option value="active">Работающие</option>
                    <option value="dismissed">Уволенные</option>
                </Select>
            </label>
        </>
    )
}
