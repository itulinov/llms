import React from 'react'
import Button from '../../Button'
import styles from './CardHeader.module.css'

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

    return (
        <header className={styles.root}>
            <h1 className={styles.title} id="editor-title">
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
