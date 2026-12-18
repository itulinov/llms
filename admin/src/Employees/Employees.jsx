import React from 'react'
import EmployeeList from './EmployeeList'
import EmployeeCard from './EmployeeCard'
import CardMessage from '../RecordCard/CardMessage'
import CardHeader from '../RecordCard/CardHeader'
import { useEmployees } from './useEmployees'
import styles from './Employees.module.css'

export default function Employees(props) {
    const { onUnauthorized, onClose, embedded = false } = props
    const model = useEmployees(props)
    const { card, error, busy } = model
    if (embedded && !card) {
        return (
            <section className={styles.root}>
                <CardHeader title="Сотрудник" onClose={onClose}>
                    <CardMessage error={error} status="Загрузка карточки…" />
                </CardHeader>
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
