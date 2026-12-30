import React from "react"
import Button from '../../../../../../Button'
import styles from './Position.module.css'

export default function Position({ row, move, disabled, compact }) {
    const { number, current, answered, timedOut } = row
    const status = answered ? 'есть ответ' : 'без ответа'
    const expiry = timedOut ? ', время истекло' : ''
    const label = 'Позиция ' + number + ', ' + status + expiry
    if (compact) {
        return <option value={number}>{label}</option>
    }

    const active = current ? 'step' : undefined
    const unavailable = disabled || row.disabled
    const select = () => move(number)

    return (
        <Button type="button" className={styles.position}
            aria-label={label} title={label} aria-current={active}
            data-answered={answered} data-expired={timedOut}
            disabled={unavailable} onClick={select}>
            {number}
        </Button>
    )
}
