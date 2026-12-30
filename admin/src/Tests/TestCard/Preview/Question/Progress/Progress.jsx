import React from "react"
import styles from './Progress.module.css'

export default function Progress({ state, assignment }) {
    const { display, answered_count, questions_count } = state
    const hidden = !display.show_progress
    const limit = assignment?.attempt_limit
    const attempt = limit > 1
        ? 'Попытка прохождения ' + assignment.attempt_number + ' из ' + limit
        : ''
    if (hidden && !attempt) {
        return null
    }

    return (
        <>
            <span className={styles.attempt}>{attempt}</span>
            <label className={styles.progress} hidden={hidden}>
                Отвечено {answered_count} из {questions_count}
                <progress value={answered_count} max={questions_count} />
            </label>
        </>
    )
}
