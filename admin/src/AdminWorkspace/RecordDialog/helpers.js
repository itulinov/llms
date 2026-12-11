export function getEditorCallbacks({ dirty, saving, setRevision }) {
    function onDirty(value) {
        dirty.current = value
    }

    function onBusy(value) {
        saving.current = value
    }

    function onSaved() {
        setRevision((revision) => revision + 1)
    }

    return { onDirty, onBusy, onSaved }
}
