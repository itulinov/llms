import React from "react"
import Button from '../../../../Button'
import CardMessage from '../../../../RecordCard/CardMessage'
import Snapshot from './Snapshot'
import { useVersionDetails } from './useVersionDetails'
import styles from './VersionDetails.module.css'

export default function VersionDetails({ selection, close }) {
    const title = 'Версия ' + selection.row.version
    const view = useVersionDetails(selection, close)
    const { dialog, dismiss, record, error, retry } = view
    const status = record ? null : 'Загрузка версии…'
    const hideRetry = !error
    const content = record && <Snapshot record={record} />

    return (
        <dialog ref={dialog} className={styles.dialog} aria-label={title}
            onCancel={dismiss}>
            <header>
                <strong>{title}</strong>
                <Button type="button" aria-label="Закрыть версию"
                    onClick={dismiss}>×</Button>
            </header>
            <div className={styles.content}>
                <CardMessage error={error} status={status} inline />
                <Button type="button" hidden={hideRetry} onClick={retry}>
                    Повторить
                </Button>
                {content}
            </div>
        </dialog>
    )
}
