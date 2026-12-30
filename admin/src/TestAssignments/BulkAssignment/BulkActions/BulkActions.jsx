import React from "react"
import Button from '../../../Button'
import { assignLabel } from '../helpers'
import styles from './BulkActions.module.css'

export default function BulkActions({ model }) {
    const { page, setPage, preview, calculate, confirm, busy } = model
    const common = { type: 'button', disabled: busy, className: styles.action }
    if (page === 'general') {
        const next = () => setPage('recipients')
        return <Button {...common} onClick={next}>Выбрать получателей</Button>
    }
    if (page === 'recipients' || !preview) {
        return (
            <Button {...common} onClick={calculate}>
                Рассчитать получателей
            </Button>
        )
    }
    const count = preview.counts.recipients
    const title = assignLabel(count)
    const disabled = busy || !count
    return (
        <>
            <Button {...common} onClick={calculate}>Пересчитать</Button>
            <Button {...common} onClick={confirm} disabled={disabled}
                aria-haspopup="dialog">{title}</Button>
        </>
    )
}
