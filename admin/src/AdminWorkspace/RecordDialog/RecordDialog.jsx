import React from "react"
import CardHeader, { CardTitleId } from '../../RecordCard/CardHeader'
import RecordContent from './RecordContent'
import { useRecordDialog } from './useRecordDialog'
import styles from './RecordDialog.module.css'

export default function RecordDialog({ currentUserId, model, onUnauthorized }) {
    const { editor, service } = model
    const { dialog, cancel, close, card, nested } = useRecordDialog(model)
    const titleId = React.useId()
    const isCard = editor?.entity !== 'service'
    const contentClass = isCard ? styles.cardContent : styles.content
    const header = isCard ? null : (
        <CardHeader title="Состояние API" onClose={close} />
    )
    const related = nested && (
        <RecordDialog
            currentUserId={currentUserId}
            model={nested}
            onUnauthorized={onUnauthorized}
        />
    )

    return (
        <CardTitleId.Provider value={titleId}>
            <dialog
                className={styles.root}
                ref={dialog}
                aria-labelledby={titleId}
                onCancel={cancel}>
                {header}
                <div className={contentClass}>
                    <RecordContent
                        currentUserId={currentUserId}
                        editor={editor}
                        service={service}
                        {...card}
                        onUnauthorized={onUnauthorized}
                    />
                </div>
            </dialog>
            {related}
        </CardTitleId.Provider>
    )
}
