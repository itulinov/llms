import React from "react"
import Button from '../Button'
import { getTypeWarningByLoss } from './conversion'
import styles from './QuestionDialog.module.css'

export default function QuestionDialog({ change, onConfirm, onCancel }) {
    const dialog = React.useRef(null)
    const titleId = React.useId()
    const messageId = React.useId()

    React.useLayoutEffect(() => {
        const node = dialog.current
        if (!node) {
            return
        }
        const origin = document.activeElement
        node.showModal()
        return () => {
            node.close()
            origin?.focus({ preventScroll: true })
        }
    }, [change])

    if (!change) {
        return null
    }

    const warning = getTypeWarningByLoss(change)

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        onCancel()
    }

    return (
        <dialog ref={dialog} className={styles.root} aria-labelledby={titleId}
            aria-describedby={messageId} onCancel={cancel}>
            <header id={titleId}>Изменение типа вопроса</header>
            <p id={messageId}>{warning}</p>
            <div className={styles.actions}>
                <Button type="button" onClick={cancel}>Отмена</Button>
                <Button type="button" onClick={onConfirm}>Изменить тип</Button>
            </div>
        </dialog>
    )
}
