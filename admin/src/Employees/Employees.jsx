import React from 'react'
import EmployeeList from './EmployeeList'
import EmployeeCard from './EmployeeCard'
import CardHeader from '../RecordCard/CardHeader'
import { useEmployees } from './useEmployees'
import styles from './Employees.module.css'

export default function Employees(props) {
    const { onUnauthorized, onClose, embedded = false } = props
    const model = useEmployees(props)
    const { card, error, busy } = model
    if (embedded && !card) {
        const message = error || 'Загрузка карточки…'
        return (
            <section className={styles.root}>
                <CardHeader title="Сотрудник" onClose={onClose} />
                <p className={styles.message} role="status">
                    {message}
                </p>
            </section>
        )
    }

    if (card) {
        return (
            <EmployeeCard
                model={model}
                onClose={onClose}
                closePrompt={props.closePrompt}
                onUnauthorized={onUnauthorized}
            />
        )
    }

    return (
        <section className={styles.root}>
            <h1 className={styles.title}>Сотрудники</h1>
            {error && (
                <p role="alert" className={styles.error}>
                    {error}
                </p>
            )}
            {busy && <p role="status">Загрузка…</p>}
            <EmployeeList model={model} />
        </section>
    )
}
