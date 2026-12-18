import React, { useEffect } from 'react'
import { flushSync } from 'react-dom'
import Button from '../../../Button'
import Assignments from '../../../Assignments'
import EmployeeForm from '../../EmployeeForm'
import CardMessage from '../../../RecordCard/CardMessage'

export default function CardPanel({ page, model, onUnauthorized, onChange }) {
    const { card, error, busy, conflict, open } = model

    useEffect(() => {
        if (model.loginError) onChange('general')
    }, [model.loginError, onChange])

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
            <div hidden={page !== 'general'} onInvalidCapture={() => {
                // Открываем форму до того, как браузер переведёт фокус на ошибочное поле.
                if (page !== 'general') flushSync(() => onChange('general'))
            }}>
                <EmployeeForm model={model} onShowPositions={() => onChange('positions')} />
            </div>
            {page === 'positions' && card.id && (
                <Assignments key={model.version} id={card.id} onMainChange={model.mainChanged}
                    onOpenRelated={model.openRelated} onUnauthorized={onUnauthorized} />
            )}
        </>
    )
}
