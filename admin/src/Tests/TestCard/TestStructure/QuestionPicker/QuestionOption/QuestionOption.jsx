import React from "react"
import { getQuestionTypeLabels } from '../../../../../Questions/helpers'
import styles from './QuestionOption.module.css'

export default function QuestionOption(props) {
    const { option, selected, single, placed, toggle } = props
    const { title, code, id, type, default_points } = option
    const types = getQuestionTypeLabels()
    const label = types[type]
    const kind = single ? 'radio' : 'checkbox'
    const checked = selected.some(row => row.id === id)
    const change = () => toggle(option)
    const available = !placed.has(id)

    return (
        <label className={styles.option}>
            <input type={kind} name="question" checked={checked}
                aria-label={title} onChange={change} />
            <span>
                <strong>{title}</strong>
                <span className={styles.exchange} hidden={available}>
                    Уже в тесте · обменять вопросы
                </span>
            </span>
            <span>{code}</span>
            <span>{label}</span>
            <span>Баллы — {default_points}</span>
        </label>
    )
}
