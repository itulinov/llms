import React from "react"
import styles from './Progress.module.css'

export default function Progress({ state }) {
    const { display, answered_count, questions_count } = state
    if (!display.show_progress) {
        return null
    }

    return (
        <label className={styles.progress}>
            Отвечено {answered_count} из {questions_count}
            <progress value={answered_count} max={questions_count} />
        </label>
    )
}
