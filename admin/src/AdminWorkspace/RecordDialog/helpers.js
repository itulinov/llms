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
        refreshLists(entity)
    }

    return { onDirty, onBusy, onSaved }
}
