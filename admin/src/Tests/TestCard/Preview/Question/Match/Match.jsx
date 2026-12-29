import React from "react"
import Select from '../../../../../Select'
import Option from './Option'
import { changePair } from '../helpers'
import styles from './Match.module.css'

export default function Match({ question, row, draft, change }) {
    const pairs = draft.pairs ?? []
    const current = pairs.find(pair => pair.left_id === row.id)
    const value = current?.right_id ?? ''

    function select(event) {
        const answer = changePair(pairs, row.id, event.target.value)
        change(answer)
    }

    return (
        <label className={styles.pair}>
            <span>{row.text}</span>
            <Select value={value} onChange={select} aria-label={row.text}>
                <option value="">Выберите соответствие</option>
                {question.right.map(option => (
                    <Option key={option.id} row={option} pairs={pairs}
                        value={value} />
                ))}
            </Select>
        </label>
    )
}
