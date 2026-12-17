import React from 'react'
import Button from '../../Button'
import styles from './CardHeader.module.css'

export const CardTitleId = React.createContext('editor-title')

export default function CardHeader({
    title,
    onClose,
    formId,
    busy
}) {
    const save = formId ? (
        <Button type="submit" form={formId} disabled={busy}>
            Сохранить
        </Button>
    ) : null

    const titleId = React.useContext(CardTitleId)
    return (
        <header className={styles.root}>
            <h1 className={styles.title} id={titleId}>
                {title}
            </h1>
            <div className={styles.actions}>
                {save}
                <Button type="button" onClick={onClose}>
                    Закрыть карточку
                </Button>
            </div>
        </header>
    )
}
