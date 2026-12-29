import React from "react"
import Input from '../../../../../Input'
import { getQuestionTypes } from '../../../../../Questions/answers'
import styles from './TextAnswer.module.css'

export default function TextAnswer({ question, draft, change }) {
    const types = getQuestionTypes()
    const numeric = question.type === types.numerical
    const field = numeric ? 'value' : 'text'
    const mode = numeric ? 'decimal' : 'text'
    const label = numeric ? 'Числовой ответ' : 'Текстовый ответ'
    const value = draft[field] ?? ''
    const input = event => change({ [field]: event.target.value })

    return (
        <Input className={styles.answer} type="text" inputMode={mode}
            autoComplete="off" aria-label={label} value={value}
            onChange={input} />
    )
}
