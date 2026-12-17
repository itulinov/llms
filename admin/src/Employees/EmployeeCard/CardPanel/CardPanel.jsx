import React from 'react'
import Button from '../../../Button'
import Assignments from '../../../Assignments'
import EmployeeAccess from '../../EmployeeAccess'
import EmployeeForm from '../../EmployeeForm'
import styles from './CardPanel.module.css'

export default function CardPanel({ page, model, onUnauthorized }) {
    const { card, error, busy, conflict, open } = model

    function reload() {
        open(card.id)
    }

    const notice = error ? (
        <p role="alert" className={styles.error}>
            {error}
        </p>
    ) : null
    const loading = busy ? <p role="status">Загрузка…</p> : null
    const refresh = conflict ? (
        <Button disabled={busy} onClick={reload}>
            Загрузить актуальную карточку
        </Button>
    ) : null

    return (
        <>
            {notice}
            {loading}
            {refresh}
            {page === 'general' && <EmployeeForm model={model} />}
            {page === 'positions' && card.id && (
                <Assignments id={card.id} onMainChange={model.mainChanged} onUnauthorized={onUnauthorized} />
            )}
            {page === 'access' && card.id && <EmployeeAccess model={model} />}
        </>
    )
}
