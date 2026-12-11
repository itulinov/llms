import React from 'react'
import Button from '../../Button'
import RecordContent from './RecordContent'
import { getEditorCallbacks } from './helpers'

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
    const callbacks = getEditorCallbacks({ dirty, saving, setRevision })
    const employee = editor?.entity === 'collaborators'
    const contentClass = employee ? styles.employeeContent : styles.content
    const header = employee ? null : (
        <header className={styles.header}>
            <h1 className={styles.title} id="editor-title">
                {title}
            </h1>
            <Button onClick={close}>Закрыть карточку</Button>
        </header>
    )

    return (
        <dialog
            className={styles.root}
            ref={dialog}
            aria-labelledby="editor-title"
            onCancel={cancel}>
            {header}
            <div className={contentClass}>
                <RecordContent
                    editor={editor}
                    onClose={close}
                    service={service}
                    {...callbacks}
                    onUnauthorized={onUnauthorized}
                />
            </div>
        </dialog>
    )
}
