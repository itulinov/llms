import React from 'react'
import Button from '../../../Button'
import Assignments from '../../../Assignments'
import EmployeeForm from '../../EmployeeForm'
import CardMessage from '../../../RecordCard/CardMessage'

export default function CardPanel({ page, model, onUnauthorized }) {
    const { card, error, busy, conflict, open } = model

    function reload() {
        open(card.id)
    }

    const refresh = conflict ? (
        <Button disabled={busy} onClick={reload}>
            Загрузить актуальную карточку
        </Button>
    ) : null

    return (
        <>
            <CardMessage error={error} status={busy ? 'Загрузка…' : model.notice} />
            {refresh}
            {page === 'general' && <EmployeeForm model={model} />}
            {page === 'positions' && card.id && (
                <Assignments id={card.id} onMainChange={model.mainChanged} onUnauthorized={onUnauthorized} />
            )}
        </>
    )
}
