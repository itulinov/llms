import React from "react"
import Button from '../../../Button'
import styles from './Actions.module.css'

export default function Actions({ model, request }) {
    const { saved, busy, setReason, trigger } = model
    const begin = () => setReason('')
    const invalidate = saved && !saved.invalidated_at && (
        <Button className={styles.invalidate} type="button" ref={trigger}
            aria-haspopup="dialog" disabled={busy} onClick={begin}>
            Аннулировать результат
        </Button>
    )
    const retry = request.error && (
        <Button type="button" onClick={request.retry} disabled={busy}>
            Повторить
        </Button>
    )

    return (
        <>
            {invalidate}
            {retry}
        </>
    )
}
