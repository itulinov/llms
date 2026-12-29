import React from "react"
import { getQuestionTypes } from '../../../../../Questions/answers'
import { toggleOption } from '../helpers'
import styles from './Choice.module.css'

export default function Choice({ question, row, draft, change }) {
    const types = getQuestionTypes()
    const multiple = question.type === types.multiple
    const type = multiple ? 'checkbox' : 'radio'
    const ids = draft.option_ids ?? []
    const checked = multiple ? ids.includes(row.id) : draft.option_id === row.id
    const limit = question.max_choices ?? Infinity
    const disabled = multiple && !checked && ids.length >= limit

    function select() {
        const answer = multiple
            ? toggleOption(ids, row.id)
            : { option_id: row.id }
        change(answer)
    }

    return (
        <label className={styles.choice}>
            <input type={type} name={question.item_id} value={row.id}
                checked={checked} disabled={disabled} onChange={select} />
            {row.text}
        </label>
    )
}
