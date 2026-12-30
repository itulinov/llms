import { useLayoutEffect, useRef, useState } from 'react'
import { getEditorCallbacks } from './helpers'

// У каждого уровня своя форма, прокрутка и подтверждение закрытия.
export function useRecordDialog(model) {
    const { editor, close: onClose, refreshLists, filterOperation } = model
    const dialog = useRef(null)
    const dirty = useRef(false)
    const saving = useRef(false)
    const changed = useRef(false)
    const [related, setRelated] = useState(null)
    const [confirming, setConfirming] = useState(false)

    useLayoutEffect(() => {
        if (!editor) {
            return
        }
        dirty.current = false
        saving.current = false
        changed.current = false
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [editor])

    async function close() {
        dialog.current.close()
        // После обновления связей пользователь уже может вводить данные.
        editor.origin?.focus({ preventScroll: true })
        onClose()
        if (changed.current && editor.refresh) {
            await editor.refresh()
            // На время загрузки inert может сбросить фокус на body.
            requestAnimationFrame(() => {
                if (document.activeElement === document.body) {
                    editor.origin?.focus({ preventScroll: true })
                }
            })
        }
    }

    function openRelated(entity, id, origin, refresh, context = {}) {
        if (saving.current || related) {
            return
        }
        function refreshParent() {
            // При возврате обновляем связи и на предыдущих уровнях вложенности.
            changed.current = true
            return refresh?.()
        }
        const { initialAssignment, bulk } = context
        setRelated({
            entity, id, origin, refresh: refreshParent, initialAssignment, bulk
        })
    }

    function requestClose() {
        if (saving.current) {
            return
        }
        if (dirty.current) {
            setConfirming(true)
            return
        }
        close()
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
    const callbacks = getEditorCallbacks({
        dirty, saving, changed, entity: editor?.entity, refreshLists
    })
    const card = {
        ...callbacks,
        closePrompt,
        onClose: requestClose,
        onOpenRelated: openRelated
    }
    if (editor?.initialAssignment) {
        card.initialAssignment = editor.initialAssignment
    }
    if (editor?.bulk && filterOperation) {
        card.onOpenAssignments = operationId => {
            filterOperation(operationId)
            close()
        }
    }
    const nested = related && {
        editor: related,
        close: () => setRelated(null),
        refreshLists
    }
    return { dialog, cancel, close, card, nested }
}
