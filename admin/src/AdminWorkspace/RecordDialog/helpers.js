export function getEditorCallbacks({ dirty, saving, changed, setRevision }) {
    function onDirty(value) {
        dirty.current = value
    }

    function onBusy(value) {
        saving.current = value
    }

    function onSaved() {
        changed.current = true
        setRevision((revision) => revision + 1)
    }

    return { onDirty, onBusy, onSaved }
}
