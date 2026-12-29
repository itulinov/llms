import React from "react"
import Button from '../../Button'
import styles from './ConfirmationDialog.module.css'

export default function ConfirmationDialog({ prompt }) {
    const dialog = React.useRef(null)
    const titleId = React.useId()
    const messageId = React.useId()

    React.useLayoutEffect(() => {
        const node = dialog.current
        if (!node) {
            return
        }
        const origin = prompt.origin
        node.showModal()
        return () => {
            node.close()
            origin?.focus({ preventScroll: true })
        }
    }, [prompt])

    if (!prompt) {
        return null
    }

    const { title, message, cancel = 'Отмена', confirm, answer } = prompt
    const hideCancel = cancel === null
    const accept = () => answer(true)

    function dismiss(event) {
        event.preventDefault()
        event.stopPropagation()
        answer(false)
    }

    return (
        <dialog ref={dialog} className={styles.root} aria-labelledby={titleId}
            aria-describedby={messageId} onCancel={dismiss}>
            <header id={titleId}>{title}</header>
            <p id={messageId}>{message}</p>
            <div className={styles.actions}>
                <Button type="button" onClick={dismiss} hidden={hideCancel}>
                    {cancel}
                </Button>
                <Button type="button" onClick={accept}>{confirm}</Button>
            </div>
        </dialog>
    )
}
