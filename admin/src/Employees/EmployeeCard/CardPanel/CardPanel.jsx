import React from "react"
import Button from '../../../Button'
import Assignments from '../../../Assignments'
import EmployeeForm from '../../EmployeeForm'
import CardMessage from '../../../RecordCard/CardMessage'
import RelatedAssignments from '../../../TestAssignments/RelatedAssignments'
import RelatedResults from '../../../TestResults/RelatedResults'
import { useEmployeeValidation } from './useEmployeeValidation'
import styles from './CardPanel.module.css'

export default function CardPanel({ page, model, onUnauthorized, onChange }) {
    const { card, error, busy, conflict, open, loginError } = model
    const hidden = page !== 'general'
    const showInvalid = useEmployeeValidation(hidden, loginError, onChange)
    const status = busy ? 'Загрузка…' : model.notice
    const reload = () => open(card.id)
    const showPositions = () => onChange('positions')
    const refresh = conflict && (
        <Button disabled={busy} onClick={reload}>
            Загрузить актуальную карточку
        </Button>
    )
    const positions = page === 'positions' && card.id && (
        <Assignments key={model.version} id={card.id}
            onMainChange={model.mainChanged} onOpenRelated={model.openRelated}
            onUnauthorized={onUnauthorized} />
    )
    const assignments = page === 'assignments' && card.id && (
        <section className={styles.testing}>
            <h2>Назначенные тесты</h2>
            <p hidden={model.canAssign}>
                Уволенному сотруднику нельзя назначить новый тест.
            </p>
            <RelatedAssignments links={model.assignments} />
        </section>
    )

    const results = page === 'results' && card.id && (
        <section className={styles.testing}>
            <h2>Результаты тестирования</h2>
            <RelatedResults links={model.results} />
        </section>
    )

    return (
        <>
            <CardMessage error={error} status={status} />
            {refresh}
            <div hidden={hidden} onInvalidCapture={showInvalid}>
                <EmployeeForm model={model} onShowPositions={showPositions} />
            </div>
            {positions}
            {assignments}
            {results}
        </>
    )
}
