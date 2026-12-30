import React from "react"
import Button from '../../../Button'
import CardMessage from '../../../RecordCard/CardMessage'
import ConfirmationDialog from '../../../RecordCard/ConfirmationDialog'
import Introduction from './Introduction'
import Question from './Question'
import Result from './Result'
import { usePreview } from './usePreview'
import styles from './Preview.module.css'

export default function Preview({ session }) {
    const { record } = session
    const player = usePreview(session)
    const { dialog, busy, dismiss, begin, prompt, error, refresh } = player
    const title = 'Предпросмотр «' + record.name + '»'
    const hideRetry = !player.retry
    const intro = !player.response && (
        <Introduction record={record} begin={begin} busy={busy} />
    )
    const question = player.state && (
        <Question key={player.attemptKey} player={player} />
    )
    const result = player.result && (
        <Result result={player.result} begin={begin} busy={busy} />
    )

    return (
        <dialog ref={dialog} className={styles.dialog} aria-label={title}
            onCancel={dismiss}>
            <div className={styles.bar}>
                <span>Предпросмотр</span>
                <strong>{record.name}</strong>
                <Button type="button" onClick={dismiss} disabled={busy}>
                    Закрыть
                </Button>
            </div>
            <div className={styles.content} aria-busy={busy}>
                <div className={styles.message}>
                    <CardMessage error={error} inline />
                    <Button type="button" onClick={refresh} disabled={busy}
                        hidden={hideRetry}>Обновить состояние</Button>
                </div>
                {intro}
                {question}
                {result}
            </div>
            <ConfirmationDialog prompt={prompt} />
        </dialog>
    )
}
