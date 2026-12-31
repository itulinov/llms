import React from "react"
import Button from '../../../../Button'
import CardHeader from '../../../../RecordCard/CardHeader'
import CardMessage from '../../../../RecordCard/CardMessage'
import ConfirmationDialog from '../../../../RecordCard/ConfirmationDialog'
import RecordFields from '../../../../TestAssignments/AssignmentCard/RecordFields'
import { getClosePrompt, getRecoveryByState } from '../helpers'
import styles from './Recovery.module.css'

export default function Recovery({ title, model, onClose, closePrompt }) {
    const { busy, error, saved, command } = model
    const action = React.useRef(null)
    React.useLayoutEffect(() => {
        if (!busy) {
            action.current.focus()
        }
    }, [busy])

    const recovery = getRecoveryByState(model)
    const { message, label, resume, warning } = recovery
    const prompt = getClosePrompt(closePrompt, warning, action.current)
    const fields = [
        ['Номер публикации', saved.version],
        ['Причина аннулирования', command.reason]
    ]
    const status = busy ? 'Выполняется запрос…' : message

    return (
        <section className={styles.root}>
            <CardHeader title={title} onClose={onClose}>
                <CardMessage error={error} />
            </CardHeader>
            <div className={styles.content}>
                <h2>{recovery.title}</h2>
                <RecordFields fields={fields} />
                <p role="status">{status}</p>
                <Button type="button" ref={action} onClick={resume}
                    disabled={busy}>
                    {label}
                </Button>
            </div>
            <ConfirmationDialog prompt={prompt} />
        </section>
    )
}
