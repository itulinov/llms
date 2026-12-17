import React, { useLayoutEffect, useRef } from 'react'
import Button from '../../Button'
import styles from './SaveChangesDialog.module.css'

export default function SaveChangesDialog({ onSave, onDiscard, onCancel }) {
    const dialog = useRef(null)
    const cancelButton = useRef(null)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        cancelButton.current.focus()
        return () => node.close()
    }, [])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        onCancel()
    }

    return (
        <dialog
            ref={dialog}
            className={styles.root}
            aria-labelledby="save-title"
            aria-describedby="save-question"
            onCancel={cancel}>
            <header>
                <span id="save-title">Внимание</span>
                <Button type="button" aria-label="Закрыть подтверждение" onClick={cancel}>×</Button>
            </header>
            <div className={styles.message}>
                <span aria-hidden="true">?</span>
                <p id="save-question">
                    {onSave ? 'Сохранить изменения?' : 'Закрыть без сохранения данных доступа к LMS?'}
                </p>
            </div>
            <footer>
                {onSave && <Button type="button" onClick={onSave}>Да</Button>}
                <Button type="button" onClick={onDiscard}>
                    {onSave ? 'Нет' : 'Закрыть без сохранения'}
                </Button>
                <Button type="button" ref={cancelButton} onClick={cancel}>Отмена</Button>
            </footer>
        </dialog>
    )
}
