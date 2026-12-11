import React from 'react'
import Input from '../../../Input'
import Select from '../../../Select'
import styles from './EmployeeFilters.module.css'

export default function EmployeeFilters({ model }) {
    const { q, setQ, setOffset, status, setStatus } = model
    return (
        <>
            <label className={styles.label}>
                Поиск
                <Input
                    value={q}
                    onChange={(e) => {
                        setQ(e.target.value)
                        setOffset(0)
                    }}
                />
            </label>
            <label className={styles.label}>
                Статус
                <Select
                    value={status}
                    onChange={(e) => {
                        setStatus(e.target.value)
                        setOffset(0)
                    }}>
                    <option value="all">Все</option>
                    <option value="active">Работающие</option>
                    <option value="dismissed">Уволенные</option>
                </Select>
            </label>
        </>
    )
}
