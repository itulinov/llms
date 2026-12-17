import React, { useState } from 'react'
import Button from '../../Button'
import RecordContent from './RecordContent'
import { getEditorCallbacks } from './helpers'

import styles from './RecordDialog.module.css'

export default function RecordDialog({ model, onUnauthorized }) {
    const {
        dialog,
        close,
        editor,
        service,
        dirty,
        saving,
        setRevision
    } = model

    const [confirming, setConfirming] = useState(false)

    function requestClose() {
        if (saving.current) return
        if (dirty.current) setConfirming(true)
        else close()
    }

    function cancel(event) {
        event.preventDefault()
        requestClose()
    }

    const closePrompt = confirming ? {
        cancel: () => setConfirming(false),
        finish: () => {
            setConfirming(false)
            close()
        }
    } : null
    const callbacks = getEditorCallbacks({ dirty, saving, setRevision })
    const isCard = editor?.entity !== 'service'
    const contentClass = isCard ? styles.cardContent : styles.content
    const header = isCard ? null : (
        <header className={styles.header}>
            <h1 className={styles.title} id="editor-title">
                Состояние API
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
                    onClose={requestClose}
                    closePrompt={closePrompt}
                    service={service}
                    {...callbacks}
                    onUnauthorized={onUnauthorized}
                />
            </div>
        </dialog>
    )
}
