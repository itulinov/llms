import React from 'react'
import { useState } from 'react'
import RecordCard from '../../RecordCard'
import PasswordActions from '../../RecordCard/PasswordActions'
import CardPanel from './CardPanel'

const sections = {
    positions: 'Должности и история'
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
            dirty={model.dirty}
            extraActions={model.canChangePassword && (
                <PasswordActions path={'collaborators/' + card.id} version={card.updated_at}
                    disabled={busy} onOpen={model.openPassword} onChanged={model.passwordChanged}
                    onUnauthorized={onUnauthorized} />
            )}
            formId={model.formId}
            onOpenRelated={model.openRelated}
            busy={busy}
            sections={card.id ? sections : undefined}
            page={page}
            onChange={setPage}>
            <CardPanel page={page} onShowPositions={() => setPage('positions')} model={model} onUnauthorized={onUnauthorized} />
        </RecordCard>
    )
}
