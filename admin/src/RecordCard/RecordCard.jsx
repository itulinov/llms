import React, { useState } from 'react'
import { flushSync } from 'react-dom'
import { CardMessageTarget } from './CardMessage'
import CardMetadata from './CardMetadata'
import CardHeader from './CardHeader'
import CardNavigation from './CardNavigation'
import SaveChangesDialog from './SaveChangesDialog'
import styles from './RecordCard.module.css'

export default function RecordCard({
    record, title, onClose, onOpenRelated, formId, busy, sections, page, onChange, children,
    closePrompt, save, dirty, extraActions, showSave = page === 'general'
}) {
    const [messageTarget, setMessageTarget] = useState(null)

    async function saveAndClose() {
        if (busy) return
        if (record.id && !dirty) {
            onClose()
            return
        }
        // Сначала показываем форму, чтобы браузер мог сфокусировать ошибочное поле.
        flushSync(() => {
            closePrompt?.cancel()
            onChange('general')
        })
        if (!document.getElementById(formId)?.reportValidity()) return
        if (!await save()) return
        if (closePrompt) closePrompt.finish()
        else onClose()
    }

    return (
        <section className={styles.root}>
            <CardHeader
                title={title}
                extraActions={extraActions}
                messageRef={setMessageTarget}
                onClose={onClose}
                onSaveAndClose={formId ? saveAndClose : undefined}
                formId={showSave ? formId : undefined}
                busy={busy}
            />
            <div className={styles.layout} inert={busy}>
                <div className={styles.sidebar}>
                    <CardNavigation page={page} onChange={onChange} sections={sections} />
                    <CardMetadata record={record} onOpenRelated={onOpenRelated} />
                </div>
                <div className={styles.panel}>
                    <CardMessageTarget.Provider value={messageTarget}>
                        {children}
                    </CardMessageTarget.Provider>
                </div>
            </div>
            {closePrompt?.confirming && (
                <SaveChangesDialog
                    onSave={dirty ? saveAndClose : undefined}
                    onDiscard={closePrompt.finish}
                    onCancel={closePrompt.cancel}
                />
            )}
        </section>
    )
}
