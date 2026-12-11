import React from 'react'
import Button from '../../Button'
import Assignments from '../../Assignments'
import EmployeeAccess from '../EmployeeAccess'
import EmployeeForm from '../EmployeeForm'
import styles from './EmployeeCard.module.css'

export default function EmployeeCard({ model, embedded, onUnauthorized }) {
    const { card, busy, conflict, open, mayLeave, setCard, setDirty } = model
    const title = card.fullname || 'Новый сотрудник'

    function back() {
        if (mayLeave()) {
            setCard(null)
            setDirty(false)
        }
    }

    function reload() {
        open(card.id)
    }

    const backButton = embedded ? null : (
        <Button disabled={busy} onClick={back}>
            К списку
        </Button>
    )
    const reloadButton = conflict ? (
        <Button disabled={busy} onClick={reload}>
            Загрузить актуальную карточку
        </Button>
    ) : null
    const access = card.id ? <EmployeeAccess model={model} /> : null
    const assignments = card.id ? (
        <Assignments id={card.id} onUnauthorized={onUnauthorized} />
    ) : null

    return (
        <div className={styles.root}>
            {backButton}
            <h2 className={styles.heading}>{title}</h2>
            <EmployeeForm model={model} />
            {reloadButton}
            {access}
            {assignments}
        </div>
    )
}
