import React from "react"
import RecordCard from '../../RecordCard'
import CardMessage from '../../RecordCard/CardMessage'
import ConfirmationDialog from '../../RecordCard/ConfirmationDialog'
import AssignmentTest from '../AssignmentTest'
import AssignmentVersion from '../AssignmentCard/AssignmentVersion'
import AssignmentPeriod from '../AssignmentCard/AssignmentPeriod'
import RecipientPreview from '../RecipientPreview'
import RecipientGroups from './RecipientGroups'
import BulkActions from './BulkActions'
import BulkOutcome from './BulkOutcome'
import { useBulkAssignment } from './useBulkAssignment'
import { discardPrompt } from './helpers'
import styles from './BulkAssignment.module.css'

export default function BulkAssignment(props) {
    const { onClose, closePrompt, onOpenAssignments } = props
    const model = useBulkAssignment(props)
    const { card, page, setPage, busy, form, error, errorId, pending } = model
    const { change, update, onUnauthorized, result } = model
    const discard = discardPrompt(closePrompt, pending)
    const prompt = discard ?? model.prompt
    const actions = <BulkActions model={model} />
    const sections = {
        general: 'Параметры назначения',
        recipients: 'Получатели',
        preview: 'Предварительный просмотр'
    }
    const parametersHidden = page !== 'general'
    const recipientsHidden = page !== 'recipients'
    const previewHidden = page !== 'preview'
    if (result || pending) {
        return (
            <BulkOutcome model={model} prompt={discard}
                onClose={onClose} onOpen={onOpenAssignments} />
        )
    }
    return (
        <RecordCard title="Массовое назначение" onClose={onClose} busy={busy}
            sections={sections} page={page} onChange={setPage}
            extraActions={actions}>
            <CardMessage error={error} id={errorId} />
            <div className={styles.card} ref={form}>
                <div hidden={parametersHidden} data-page="general">
                    <AssignmentTest card={card} change={change}
                        onUnauthorized={onUnauthorized} />
                    <AssignmentVersion card={card} model={model} />
                    <AssignmentPeriod card={card} update={update} />
                </div>
                <div hidden={recipientsHidden} data-page="recipients">
                    <RecipientGroups model={model} />
                </div>
                <div hidden={previewHidden} data-page="preview">
                    <RecipientPreview model={model} />
                </div>
            </div>
            <ConfirmationDialog prompt={prompt} />
        </RecordCard>
    )
}
