import React from 'react'
import Button from '../../Button'
import RecordContent from './RecordContent'

import styles from './RecordDialog.module.css'

export default function RecordDialog({ model, onUnauthorized }) {
    const {
        dialog,
        close,
        editor,
        entities,
        service,
        dirty,
        saving,
        setRevision
    } = model
    const title =
        editor?.entity === 'service' ? 'Состояние API' : entities[editor?.entity]

    function cancel(event) {
        event.preventDefault()
        close()
    }
    function onDirty(value) {
        dirty.current = value
    }
    function onBusy(value) {
        saving.current = value
    }
    function onSaved() {
        setRevision((revision) => revision + 1)
    }

    return (
        <dialog
            className={styles.root}
            ref={dialog}
            aria-labelledby="editor-title"
            onCancel={cancel}>
            <header className={styles.header}>
                <h1 className={styles.title} id="editor-title">
                    {title}
                </h1>
                <Button onClick={close}>Закрыть карточку</Button>
            </header>
            <div className={styles.content}>
                <RecordContent
                    editor={editor}
                    service={service}
                    onDirty={onDirty}
                    onBusy={onBusy}
                    onSaved={onSaved}
                    onUnauthorized={onUnauthorized}
                />
            </div>
        </dialog>
    )
}
