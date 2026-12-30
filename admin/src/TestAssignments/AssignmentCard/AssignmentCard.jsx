import React from "react"
import RecordCard from '../../RecordCard'
import CardHeader from '../../RecordCard/CardHeader'
import CardMessage from '../../RecordCard/CardMessage'
import { useTestAssignment } from '../useTestAssignment'
import AssignmentActions from './AssignmentActions'
import AssignmentCommand from './AssignmentCommand'
import AssignmentGeneral from './AssignmentGeneral'
import AssignmentHistory from './AssignmentHistory'
import AssignmentProgress from './AssignmentProgress'
import styles from './AssignmentCard.module.css'

export default function AssignmentCard(props) {
    const { onClose, onOpenRelated, closePrompt } = props
    const formId = React.useId()
    const model = useTestAssignment(props)
    const { saved, page, setPage, save, busy, allowed, pending } = model
    if (!saved) {
        return (
            <CardHeader title="Назначение теста" onClose={onClose}>
                <CardMessage error={model.error} status="Загрузка карточки…" />
            </CardHeader>
        )
    }
    const title = saved.id
        ? saved.test_name + ' — Назначение теста'
        : 'Новое назначение теста'
    const sections = saved.id
        ? { progress: 'Прохождение', history: 'История изменений' }
        : {}
    const showSave = !pending && Boolean(allowed.create || allowed.update)
    const shared = { model, onOpen: onOpenRelated }
    const actions = <AssignmentActions {...shared} />
    const hidden = page !== 'general'
    const progress = page === 'progress' && <AssignmentProgress saved={saved} />
    const history = page === 'history' && <AssignmentHistory {...shared} />
    const error = model.command ? null : model.error
    const locked = Boolean(pending)
    const status = pending && !busy
        ? 'Повторите запрос для получения подтверждения.'
        : model.notice
    return (
        <RecordCard title={title} record={saved} onClose={onClose}
            onOpenRelated={onOpenRelated} closePrompt={closePrompt}
            sections={sections} page={page} onChange={setPage}
            save={save} busy={busy} dirty={model.dirty} extraActions={actions}
            formId={formId} sharedForm showSave={showSave}>
            <CardMessage error={error} status={status} id={model.errorId} />
            <div ref={model.form} className={styles.card}>
                <form id={formId} onSubmit={save} hidden={hidden}
                    data-page="general" inert={locked}>
                    <AssignmentGeneral {...shared} />
                </form>
                {progress}
                {history}
                <AssignmentCommand model={model} />
            </div>
        </RecordCard>
    )
}
