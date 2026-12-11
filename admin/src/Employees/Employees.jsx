import React from 'react'
import EmployeeList from './EmployeeList'
import EmployeeCard from './EmployeeCard'
import { useEmployees } from './useEmployees'
import styles from './Employees.module.css'

export default function Employees(props) {
    const { onUnauthorized, embedded = false } = props
    const model = useEmployees(props)
    const { card, error, busy } = model
    if (embedded && !card) {
        return <p role="status">{error || 'Загрузка карточки…'}</p>
    }

    const title = embedded ? 'Карточка сотрудника' : 'Сотрудники'
    const notice = error ? (
        <p role="alert" className={styles.error}>
            {error}
        </p>
    ) : null
    const loading = busy ? <p role="status">Загрузка…</p> : null
    const content = card ? (
        <EmployeeCard
            model={model}
            embedded={embedded}
            onUnauthorized={onUnauthorized}
        />
    ) : (
        <EmployeeList model={model} />
    )

    return (
        <section className={styles.root}>
            <h1 className={styles.title}>{title}</h1>
            {notice}
            {loading}
            {content}
        </section>
    )
}
