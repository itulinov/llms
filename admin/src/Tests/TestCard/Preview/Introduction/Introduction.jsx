import React from "react"
import Button from '../../../../Button'
import { formatTime } from '../../../preview'
import styles from './Introduction.module.css'

export default function Introduction({ record, begin, busy }) {
    const { description, instructions } = record.data
    const time = formatTime(record.time_limit_seconds)
    const limit = time ? 'Время на тест — ' + time : ''

    return (
        <section className={styles.intro}>
            <h2 tabIndex="-1">{record.name}</h2>
            <div className={styles.details}>
                <span>Вопросов — {record.selected_questions_count}</span>
                <span>{limit}</span>
            </div>
            <p>{description}</p>
            <p className={styles.instructions}>{instructions}</p>
            <p className={styles.note}>
                Результат не сохраняется в истории прохождений.
            </p>
            <Button type="button" disabled={busy} onClick={begin}>
                Начать
            </Button>
        </section>
    )
}
