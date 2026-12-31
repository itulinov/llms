export function getEditorCallbacks(params) {
    const { dirty, saving, changed, entity, refreshLists } = params

    function onDirty(value) {
        dirty.current = value
    }

    function onBusy(value) {
        saving.current = value
    }

    function onSaved() {
        changed.current = true
        refreshLists(entity, params.id)
    }

    return { onDirty, onBusy, onSaved }
}

// К той же записи можно вернуться через несколько связанных карточек.
// Передаём информацию о её изменении при закрытии именно этой ветки.
export function getRelatedCallbacks({ editor, changed, refresh, refreshLists }) {
    let parentChanged = false

    function onSaved(entity, id) {
        if (entity === editor.entity && (!editor.id || id === editor.id)) {
            parentChanged = true
        }
        refreshLists(entity, id)
    }

    function onReturn() {
        changed.current = true
        return refresh?.(parentChanged)
    }

    return { refreshLists: onSaved, refresh: onReturn }
}
