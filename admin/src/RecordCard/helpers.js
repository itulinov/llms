import { flushSync } from 'react-dom'

export function getSaveActions(props) {
    const { record, busy, dirty, onClose, closePrompt, onChange, save } = props
    const { formId, sharedForm, showSave = props.page === 'general' } = props

    async function saveAndClose() {
        if (busy) {
            return
        }
        if (record.id && !dirty && !props.saveUnchanged) {
            onClose()
            return
        }
        flushSync(() => {
            closePrompt?.cancel()
            // Общая форма сама открывает раздел с ошибочным полем.
            if (!sharedForm) {
                onChange('general')
            }
        })
        const form = document.getElementById(formId)
        if (!form?.reportValidity()) {
            return
        }
        const saved = await save()
        if (saved) {
            const finish = closePrompt?.finish ?? onClose
            finish()
        }
    }

    const editable = formId && (!sharedForm || showSave)
    return {
        formId: showSave ? formId : undefined,
        onSaveAndClose: editable ? saveAndClose : undefined,
        onConfirm: dirty ? saveAndClose : undefined
    }
}
