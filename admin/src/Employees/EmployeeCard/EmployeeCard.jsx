import React from "react"
import RecordCard from '../../RecordCard'
import Button from '../../Button'
import PasswordActions from '../../RecordCard/PasswordActions'
import CardPanel from './CardPanel'
import styles from './EmployeeCard.module.css'

export default function EmployeeCard(props) {
    const { model, onClose, closePrompt, onUnauthorized } = props
    const { card, busy, mayLeave, setCard, setDirty, canAssign } = model
    const [page, setPage] = React.useState('general')
    const title = card.fullname
        ? card.fullname + ' — Сотрудник'
        : 'Новый сотрудник'
    const sections = card.id ? {
        positions: 'Должности и история',
        assignments: 'Назначенные тесты',
        results: 'Результаты тестирования'
    } : undefined
    const path = 'collaborators/' + card.id
    const password = model.canChangePassword && (
        <PasswordActions path={path} version={card.updated_at}
            disabled={busy} onOpen={model.openPassword}
            onChanged={model.passwordChanged} onUnauthorized={onUnauthorized} />
    )
    const disabled = busy || !canAssign
    const actions = card.id && (
        <>
            <Button type="button" className={styles.assign} disabled={disabled}
                aria-haspopup="dialog" onClick={model.assignTest}>
                Назначить тест
            </Button>
            {password}
        </>
    )
    const close = onClose ?? back

    function back() {
        if (mayLeave()) {
            setCard(null)
            setDirty(false)
        }
    }

    return (
        <RecordCard record={card} title={title} onClose={close}
            closePrompt={closePrompt} save={model.save} dirty={model.dirty}
            extraActions={actions} formId={model.formId} showSave
            onOpenRelated={model.openRelated} busy={busy}
            sections={sections} page={page} onChange={setPage}>
            <CardPanel page={page} onChange={setPage} model={model}
                onUnauthorized={onUnauthorized} />
        </RecordCard>
    )
}
