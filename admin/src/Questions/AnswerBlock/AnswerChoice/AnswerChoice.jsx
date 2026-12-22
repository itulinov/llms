import React from "react"
import styles from './AnswerChoice.module.css'

export default function AnswerChoice({ control, checked, onChange }) {
    if (!control) {
        return null
    }

    return (
        <label className={styles.choice}>
            <input type={control} name="is_correct" checked={checked}
                onChange={onChange} />
            Правильный ответ
        </label>
    )
}
