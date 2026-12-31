import React from "react"
import { getSaveActions } from './helpers'
import { CardMessageTarget } from './CardMessage'
import CardMetadata from './CardMetadata'
import CardHeader from './CardHeader'
import CardNavigation from './CardNavigation'
import SaveChangesDialog from './SaveChangesDialog'
import styles from './RecordCard.module.css'

export default function RecordCard(props) {
    const { record, title, onClose, onOpenRelated, busy, extraActions } = props
    const { sections, page, onChange, children, closePrompt } = props
    const [messageTarget, setMessageTarget] = React.useState(null)
    const metadata = record && (
        <CardMetadata record={record} onOpenRelated={onOpenRelated} />
    )
    const { formId, onSaveAndClose, onConfirm } = getSaveActions(props)
    const prompt = closePrompt?.confirming && (
        <SaveChangesDialog
            onSave={onConfirm}
            onDiscard={closePrompt.finish}
            onCancel={closePrompt.cancel}
        />
    )

    return (
        <section className={styles.root}>
            <CardHeader
                title={title}
                extraActions={extraActions}
                messageRef={setMessageTarget}
                onClose={onClose}
                onSaveAndClose={onSaveAndClose}
                formId={formId}
                busy={busy}
            />
            <div className={styles.layout} inert={busy}>
                <div className={styles.sidebar}>
                    <CardNavigation
                        page={page}
                        onChange={onChange}
                        sections={sections}
                    />
                    {metadata}
                </div>
                <div className={styles.panel}>
                    <CardMessageTarget.Provider value={messageTarget}>
                        {children}
                    </CardMessageTarget.Provider>
                </div>
            </div>
            {prompt}
        </section>
    )
}
