import React, { useId, useLayoutEffect, useRef, useState } from 'react'
import CardHeader, { CardTitleId } from '../../RecordCard/CardHeader'
import RecordContent from './RecordContent'
import { getEditorCallbacks } from './helpers'

import styles from './RecordDialog.module.css'

export default function RecordDialog({ currentUserId, model, onUnauthorized }) {
    const { editor, service, close, setRevision } = model
    return (
        <DialogLayer
            currentUserId={currentUserId}
            editor={editor}
            service={service}
            onClose={close}
            setRevision={setRevision}
            onUnauthorized={onUnauthorized}
        />
    )
}

// У каждого уровня своя форма, прокрутка и подтверждение закрытия.
function DialogLayer({ currentUserId, editor, service, onClose, setRevision, onUnauthorized }) {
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

    const closePrompt = {
        confirming,
        cancel: () => setConfirming(false),
        finish: () => {
            setConfirming(false)
            close()
        }
    }
    const callbacks = getEditorCallbacks({ dirty, saving, changed, setRevision })
    const isCard = editor?.entity !== 'service'
    const contentClass = isCard ? styles.cardContent : styles.content
    return (
        <CardTitleId.Provider value={titleId}>
            <dialog
                className={styles.root}
                ref={dialog}
                aria-labelledby={titleId}
                onCancel={cancel}>
                {!isCard && <CardHeader title="Состояние API" onClose={close} />}
                <div className={contentClass}>
                    <RecordContent
                        currentUserId={currentUserId}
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
                    currentUserId={currentUserId}
                    editor={related}
                    setRevision={setRevision}
                    onUnauthorized={onUnauthorized}
                    onClose={() => setRelated(null)}
                />
            )}
        </CardTitleId.Provider>
    )
}
