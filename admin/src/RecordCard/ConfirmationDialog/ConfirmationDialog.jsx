import React from "react"
import Button from '../../Button'
import styles from './ConfirmationDialog.module.css'

export default function ConfirmationDialog({ prompt, children }) {
    const dialog = React.useRef(null)
    const titleId = React.useId()
    const messageId = React.useId()
    const origin = prompt?.origin
    const open = Boolean(prompt)
    React.useLayoutEffect(() => {
        const node = dialog.current
        if (!node) {
            return
        }
        // При восстановлении черновика родитель откроется в том же коммите.
        if (node.parentElement.closest('dialog:not([open])')) {
            queueMicrotask(() => {
                if (dialog.current === node && !node.open) {
                    node.showModal()
                }
            })
        } else {
            node.showModal()
        }
        return () => {
            node.close()
            origin?.focus({ preventScroll: true })
        }
    }, [open, origin])

    if (!prompt) {
        return null
    }

    const { title, message, cancel = 'Отмена', confirm, answer } = prompt
    const button = { type: 'button', disabled: prompt.busy }
    const accept = () => answer(true)

    function dismiss(event) {
        event.preventDefault()
        event.stopPropagation()
        if (!prompt.busy) {
            answer(false)
        }
    }

    return (
        <dialog ref={dialog} className={styles.root} aria-labelledby={titleId}
            aria-describedby={messageId} onCancel={dismiss}>
            <header id={titleId}>{title}</header>
            <p id={messageId}>{message}</p>
            {children}
            <div className={styles.actions}>
                <Button {...button} onClick={dismiss}>{cancel}</Button>
                <Button {...button} onClick={accept}>{confirm}</Button>
            </div>
        </dialog>
    )
}
