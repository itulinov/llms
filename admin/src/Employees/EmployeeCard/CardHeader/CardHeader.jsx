import React from 'react'
import Button from '../../../Button'
import styles from './CardHeader.module.css'

export default function CardHeader({
    title,
    onClose,
    saveVisible = false,
    busy
}) {
    const save = saveVisible ? (
        <Button type="submit" form="employee-details" disabled={busy}>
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
