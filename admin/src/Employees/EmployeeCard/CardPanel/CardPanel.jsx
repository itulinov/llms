import React from "react"
import { flushSync } from 'react-dom'
import Button from '../../../Button'
import Assignments from '../../../Assignments'
import EmployeeForm from '../../EmployeeForm'
import CardMessage from '../../../RecordCard/CardMessage'
import RelatedAssignments from '../../../TestAssignments/RelatedAssignments'
import styles from './CardPanel.module.css'

export default function CardPanel({ page, model, onUnauthorized, onChange }) {
    const { card, error, busy, conflict, open, loginError } = model
    const hidden = page !== 'general'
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
        <section className={styles.assignments}>
            <h2>Назначенные тесты</h2>
            <p hidden={model.canAssign}>
                Уволенному сотруднику нельзя назначить новый тест.
            </p>
            <RelatedAssignments links={model.assignments} />
        </section>
    )

    React.useEffect(() => {
        if (loginError) {
            onChange('general')
        }
    }, [loginError, onChange])

    function showInvalid() {
        if (hidden) {
            flushSync(() => onChange('general'))
        }
    }

    return (
        <>
            <CardMessage error={error} status={status} />
            {refresh}
            <div hidden={hidden} onInvalidCapture={showInvalid}>
                <EmployeeForm model={model} onShowPositions={showPositions} />
            </div>
            {positions}
            {assignments}
        </>
    )
}
