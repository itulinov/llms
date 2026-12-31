import React from "react"
import CardField from '../../../RecordCard/CardField'
import CardMessage from '../../../RecordCard/CardMessage'
import ConfirmationDialog from '../../../RecordCard/ConfirmationDialog'
import { getAssignmentActions } from '../../helpers'
import AssignmentPeriod from '../AssignmentPeriod'
import AssignmentVersion from '../AssignmentVersion'
import { getCommandByAction } from '../helpers'
import styles from './AssignmentCommand.module.css'

export default function AssignmentCommand({ model }) {
    const { command, busy, saved, draft, answer, update } = model
    if (!command) {
        return <ConfirmationDialog prompt={model.prompt} />
    }
    const { action, input } = command
    const labels = getCommandByAction(action, saved, draft, model.conflict)
    const locked = busy || model.conflict
    const prompt = { ...labels, answer, busy, origin: model.origin.current }
    const actions = getAssignmentActions()
    const extend = action === actions.extend && (
        <CardField wide card={input} update={update} type="datetime-local"
            label="Новый срок окончания" name="due_at" />
    )
    const cancel = action === actions.cancel && (
        <CardField wide card={input} update={update}
            label="Причина отмены" name="reason" />
    )
    const reassign = action === actions.reassign && (
        <>
            <AssignmentVersion card={input} model={model} />
            <AssignmentPeriod card={input} update={update} />
        </>
    )

    return (
        <ConfirmationDialog prompt={prompt}>
            <div className={styles.fields}>
                <div className={styles.inputs} inert={locked}>
                    {extend}
                    {cancel}
                    {reassign}
                </div>
                <CardMessage inline id={model.errorId} error={model.error} />
            </div>
        </ConfirmationDialog>
    )
}
