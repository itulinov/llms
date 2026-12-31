import React from "react"
import CardField from '../../../RecordCard/CardField'
import styles from './AssignmentPeriod.module.css'

export default function AssignmentPeriod({ card, update }) {
    const fields = { card, update, wide: true }
    return (
        <div className={styles.period}>
            <CardField {...fields} type="datetime-local"
                label="Доступен с" name="available_from" />
            <CardField {...fields} type="datetime-local"
                label="Срок окончания" name="due_at" />
            <CardField {...fields} name="time_limit_seconds"
                label="Индивидуальный лимит времени, с" />
            <p>
                Даты указаны по местному времени. Без даты начала тест доступен
                сразу. Пустые поля срока и лимита сохраняют ограничения теста.
            </p>
        </div>
    )
}
