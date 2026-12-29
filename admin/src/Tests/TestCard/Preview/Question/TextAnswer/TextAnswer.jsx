import React from "react"
import Input from '../../../../../Input'
import { getQuestionTypes } from '../../../../../Questions/answers'
import styles from './TextAnswer.module.css'

export default function TextAnswer({ question, draft, change }) {
    const types = getQuestionTypes()
    const numeric = question.type === types.numerical
    const field = numeric ? 'value' : 'text'
    const value = draft[field] ?? ''
    const input = event => change({ [field]: event.target.value })
    if (!numeric) {
        return (
            <textarea className={styles.answer} rows={3} autoComplete="off"
                aria-label="Текстовый ответ" value={value} onChange={input} />
        )
    }

    return (
        <Input className={styles.answer} type="text" inputMode="decimal"
            autoComplete="off" aria-label="Числовой ответ" value={value}
            onChange={input} />
    )
}
