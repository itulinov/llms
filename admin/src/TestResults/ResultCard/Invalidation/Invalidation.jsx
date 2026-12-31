import React from "react"
import CardField from '../../../RecordCard/CardField'
import CardMessage from '../../../RecordCard/CardMessage'
import ConfirmationDialog from '../../../RecordCard/ConfirmationDialog'
import { getInvalidationPrompt } from './helpers'
import styles from './Invalidation.module.css'

export default function Invalidation({ model }) {
    const { command, setReason, error, errorId, busy } = model
    const prompt = getInvalidationPrompt(model, model.trigger.current)
    if (!prompt) {
        return null
    }
    const update = (_, value) => setReason(value)
    const status = busy ? 'Выполняется аннулирование…' : null

    return (
        <ConfirmationDialog prompt={prompt}>
            <div className={styles.fields}>
                <div inert={busy}>
                    <CardField wide required card={command} update={update}
                        name="reason" label="Причина аннулирования" />
                </div>
                <CardMessage inline error={error} status={status} id={errorId} />
            </div>
        </ConfirmationDialog>
    )
}
