import React from 'react'
import { flushSync } from 'react-dom'
import CardHeader from './CardHeader'
import CardNavigation from './CardNavigation'
import SaveChangesDialog from './SaveChangesDialog'
import styles from './RecordCard.module.css'

export default function RecordCard({
    title, onClose, formId, busy, sections, page, onChange, children,
    closePrompt, save, dirty, accessDraft = false
}) {
    async function saveAndClose() {
        // Сначала показываем форму, чтобы браузер мог сфокусировать ошибочное поле.
        flushSync(() => {
            closePrompt.cancel()
            onChange('general')
        })
        if (!document.getElementById(formId)?.reportValidity()) return
        if (!await save()) return
        if (accessDraft) onChange('access')
        else closePrompt.finish()
    }

    return (
        <section className={styles.root}>
            <CardHeader
                title={title}
                onClose={onClose}
                formId={page === 'general' ? formId : undefined}
                busy={busy}
            />
            <div className={styles.layout} inert={busy}>
                <CardNavigation page={page} onChange={onChange} sections={sections} />
                <div className={styles.panel}>{children}</div>
            </div>
            {closePrompt && (
                <SaveChangesDialog
                    onSave={dirty ? saveAndClose : undefined}
                    onDiscard={closePrompt.finish}
                    onCancel={closePrompt.cancel}
                />
            )}
        </section>
    )
}
