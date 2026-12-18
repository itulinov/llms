import React, { useId, useLayoutEffect, useRef, useState } from 'react'
import { CardTitleId } from '../../RecordCard/CardHeader'
import Button from '../../Button'
import RecordContent from './RecordContent'
import { getEditorCallbacks } from './helpers'

import styles from './RecordDialog.module.css'

export default function RecordDialog({ model, onUnauthorized }) {
    const { editor, service, close, setRevision } = model
    return (
        <DialogLayer
            editor={editor}
            service={service}
            onClose={close}
            setRevision={setRevision}
            onUnauthorized={onUnauthorized}
        />
    )
}

// У каждого уровня своя форма, прокрутка и подтверждение закрытия.
function DialogLayer({ editor, service, onClose, setRevision, onUnauthorized }) {
    const dialog = useRef(null)
    const dirty = useRef(false)
    const saving = useRef(false)
    const changed = useRef(false)
    const titleId = useId()
    const [related, setRelated] = useState(null)
    const [confirming, setConfirming] = useState(false)

    useLayoutEffect(() => {
        if (!editor) return
        dirty.current = false
        saving.current = false
        changed.current = false
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [editor])

    async function close() {
        dialog.current.close()
        onClose()
        if (changed.current && editor.refresh) await editor.refresh()
        if (editor.origin) {
            requestAnimationFrame(() => editor.origin.focus({ preventScroll: true }))
        }
    }

    function openRelated(entity, id, origin, refresh) {
        if (saving.current || related) return
        function refreshParent() {
            // При возврате обновляем связи и на предыдущих уровнях вложенности.
            changed.current = true
            return refresh?.()
        }
        setRelated({ entity, id, origin, refresh: refreshParent })
    }

    function requestClose() {
        if (saving.current) return
        if (dirty.current) setConfirming(true)
        else close()
    }

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        requestClose()
    }

    const closePrompt = confirming ? {
        cancel: () => setConfirming(false),
        finish: () => {
            setConfirming(false)
            close()
        }
    } : null
    const callbacks = getEditorCallbacks({ dirty, saving, changed, setRevision })
    const isCard = editor?.entity !== 'service'
    const contentClass = isCard ? styles.cardContent : styles.content
    const header = isCard ? null : (
        <header className={styles.header}>
            <h1 className={styles.title} id={titleId}>
                Состояние API
            </h1>
            <Button onClick={close}>Закрыть карточку</Button>
        </header>
    )

    return (
        <CardTitleId.Provider value={titleId}>
            <dialog
                className={styles.root}
                ref={dialog}
                aria-labelledby={titleId}
                onCancel={cancel}>
                {header}
                <div className={contentClass}>
                    <RecordContent
                        editor={editor}
                        onOpenRelated={openRelated}
                        onClose={requestClose}
                        closePrompt={closePrompt}
                        service={service}
                        {...callbacks}
                        onUnauthorized={onUnauthorized}
                    />
                </div>
            </dialog>
            {related && (
                <DialogLayer
                    editor={related}
                    setRevision={setRevision}
                    onUnauthorized={onUnauthorized}
                    onClose={() => setRelated(null)}
                />
            )}
        </CardTitleId.Provider>
    )
}
