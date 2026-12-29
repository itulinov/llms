import React from "react"
import Button from '../../../../../Button'
import styles from './Position.module.css'

export default function Position({ row, move, disabled }) {
    const { number, current, answered } = row
    const active = current ? 'step' : undefined
    const status = answered ? 'есть ответ' : 'без ответа'
    const expiry = row.timedOut ? ', время истекло' : ''
    const label = 'Позиция ' + number + ', ' + status + expiry
    const unavailable = disabled || row.disabled
    const select = () => move(number)

    return (
        <Button type="button" className={styles.position}
            aria-label={label} aria-current={active} data-answered={answered}
            disabled={unavailable} onClick={select}>
            {number}
        </Button>
    )
}
