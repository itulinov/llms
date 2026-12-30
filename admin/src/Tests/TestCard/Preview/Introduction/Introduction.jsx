import React from "react"
import Button from '../../../../Button'
import { formatTime } from '../../../preview'
import { getPreviewRules } from './helpers'
import styles from './Introduction.module.css'

export default function Introduction({ record, player }) {
    const { begin, busy, response } = player
    if (response) {
        return null
    }

    const { description, instructions } = record.data
    const rules = getPreviewRules(record)
    const time = formatTime(record.time_limit_seconds)
    const limit = time ? 'Время на тест — ' + time : 'Без общего лимита времени'

    return (
        <section className={styles.intro}>
            <h2 tabIndex="-1">{record.name}</h2>
            <div className={styles.details}>
                <span>Вопросов — {record.selected_questions_count}</span>
                <span>Попыток прохождения — {rules.limit}</span>
                <span>{limit}</span>
            </div>
            <p>{description}</p>
            <p className={styles.instructions}>{instructions}</p>
            <div className={styles.rules}>
                <h3>Правила прохождения</h3>
                <p>{rules.passing}</p>
                <p>{rules.credit}</p>
                <p>{rules.repeat}</p>
                <p>{rules.deadline}</p>
            </div>
            <p className={styles.note}>
                Результат не сохраняется в истории прохождений.
            </p>
            <Button type="button" disabled={busy} onClick={begin}>
                Начать
            </Button>
        </section>
    )
}
