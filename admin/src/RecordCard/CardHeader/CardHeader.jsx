import React from 'react'
import Button from '../../Button'
import styles from './CardHeader.module.css'

export const CardTitleId = React.createContext('editor-title')

export default function CardHeader({
    title,
    onClose,
    onSaveAndClose,
    formId,
    busy,
    extraActions,
    messageRef,
    children
}) {
    const titleId = React.useContext(CardTitleId)
    return (
        <header className={styles.root}>
            <div className={styles.titleBar}>
                <h1 className={styles.title} id={titleId}>{title}</h1>
                <button className={styles.close} type="button" aria-label="Закрыть карточку"
                    title="Закрыть карточку" onClick={onClose}>
                    <svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12">
                        <path d="M1 1L11 11M11 1L1 11" stroke="currentColor" strokeWidth="1.25" />
                    </svg>
                </button>
            </div>
            {(onSaveAndClose || messageRef || children) && (
                <div className={styles.actions}>
                    {formId && (
                        <Button type="submit" form={formId} disabled={busy}>Сохранить</Button>
                    )}
                    {onSaveAndClose && (
                        <Button type="button" onClick={onSaveAndClose} disabled={busy}>
                            Сохранить и закрыть
                        </Button>
                    )}
                    {extraActions}
                    <div className={styles.messages} ref={messageRef}>{children}</div>
                </div>
            )}
        </header>
    )
}
