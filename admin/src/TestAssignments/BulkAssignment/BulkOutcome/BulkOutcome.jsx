import React from "react"
import Button from '../../../Button'
import CardHeader from '../../../RecordCard/CardHeader'
import CardMessage from '../../../RecordCard/CardMessage'
import ConfirmationDialog from '../../../RecordCard/ConfirmationDialog'
import { publicationText } from '../../AssignmentCard/publications'
import BulkResult from './BulkResult'
import styles from './BulkOutcome.module.css'

export default function BulkOutcome({ model, prompt, onOpen, onClose }) {
    const { card, pending, busy, retry, result, error } = model
    const title = 'Массовое назначение'
    const action = React.useRef(null)
    React.useLayoutEffect(() => {
        if (!busy) {
            action.current.focus()
        }
    }, [busy, result])

    if (result) {
        return (
            <section className={styles.root}>
                <CardHeader title={title} onClose={onClose} />
                <BulkResult model={model} action={action} onOpen={onOpen} />
            </section>
        )
    }

    const publication = publicationText(card)
    const count = pending.body.expected_count
    const status = busy ? 'Выполняется назначение…' : 'Подтверждение не получено'
    return (
        <section className={styles.root}>
            <CardHeader title={title} onClose={onClose}>
                <CardMessage error={error} />
            </CardHeader>
            <div role="status">
                <h2>{status}</h2>
                <p>{publication}</p>
                <p>Получателей — {count}</p>
                <p hidden={busy}>
                    Повторите исходный запрос, чтобы получить результат операции.
                </p>
                <Button ref={action} type="button" onClick={retry}
                    disabled={busy}>
                    Повторить запрос
                </Button>
            </div>
            <ConfirmationDialog prompt={prompt} />
        </section>
    )
}
