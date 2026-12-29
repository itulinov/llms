import React from "react"
import Select from '../../../../../Select'
import Option from './Option'
import { changePair } from '../helpers'
import styles from './Match.module.css'

export default function Match({ question, row, draft, change, match }) {
    const [active, setActive] = React.useState(false)
    const pairs = draft.pairs ?? []
    const current = match.selected.get(row.id)
    const value = current?.id ?? ''
    // У длинного списка вне фокуса нужен только выбранный вариант.
    const compact = current ? [current] : []
    const full = active || question.right.length <= 20
    const options = full ? question.right : compact
    const activate = () => setActive(true)
    const deactivate = () => setActive(false)
    const focus = event => event.currentTarget.focus()

    function select(event) {
        const answer = changePair(pairs, row.id, event.target.value)
        change(answer)
    }

    return (
        <label className={styles.pair}>
            <span>{row.text}</span>
            <Select value={value} onChange={select} aria-label={row.text}
                onPointerDown={focus} onFocus={activate} onBlur={deactivate}>
                <option value="">Выберите соответствие</option>
                {options.map(option => (
                    <Option key={option.id} row={option} used={match.used}
                        value={value} />
                ))}
            </Select>
        </label>
    )
}
