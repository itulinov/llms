import React from "react"
import Button from '../../../../../Button'
import { moveOption } from '../helpers'
import styles from './Ranking.module.css'

export default function Ranking({ row, index, draft, change }) {
    const { ordered_ids } = draft
    const first = index === 0
    const last = index === ordered_ids.length - 1
    const up = 'Переместить вверх «' + row.text + '»'
    const down = 'Переместить вниз «' + row.text + '»'
    const number = index + 1

    function move(event, direction) {
        const button = event.currentTarget
        const line = button.parentElement
        const next = moveOption(ordered_ids, index, direction)
        change(next)
        requestAnimationFrame(() => {
            const available = line.querySelector(':enabled')
            const target = button.disabled ? available : button
            target?.focus()
        })
    }

    const raise = event => move(event, -1)
    const lower = event => move(event, 1)
    return (
        <div className={styles.row}>
            <span>{number}.</span>
            <span>{row.text}</span>
            <Button type="button" aria-label={up} onClick={raise}
                disabled={first}>↑</Button>
            <Button type="button" aria-label={down} onClick={lower}
                disabled={last}>↓</Button>
        </div>
    )
}
