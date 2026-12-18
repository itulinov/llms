import React from 'react'
import { useState } from 'react'
import RecordCard from '../../RecordCard'
import CardPanel from './CardPanel'

const sections = {
    positions: 'Должности и история',
    access: 'Доступ в LMS'
}

export default function EmployeeCard({ model, onClose, closePrompt, onUnauthorized }) {
    const { card, busy, mayLeave, setCard, setDirty } = model
    const [page, setPage] = useState('general')
    const title = card.fullname
        ? card.fullname + ' — Сотрудник'
        : 'Новый сотрудник'

    function back() {
        if (mayLeave()) {
            setCard(null)
            setDirty(false)
        }
    }

    return (
        <RecordCard
            record={card}
            title={title}
            onClose={onClose || back}
            closePrompt={closePrompt}
            save={model.save}
            accessDraft={Boolean(model.login || model.password || model.confirm)}
            dirty={model.dirty}
            formId={model.formId}
            onOpenRelated={model.openRelated}
            busy={busy}
            sections={card.id ? sections : undefined}
            page={page}
            onChange={setPage}>
            <CardPanel page={page} model={model} onUnauthorized={onUnauthorized} />
        </RecordCard>
    )
}
