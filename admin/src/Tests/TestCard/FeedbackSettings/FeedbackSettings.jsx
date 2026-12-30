import React from "react"
import Results from './Results'
import styles from './FeedbackSettings.module.css'

export default function FeedbackSettings({ data, updateData }) {
    function change(event) {
        updateData({ completion_message: event.target.value })
    }

    return (
        <div className={styles.feedback}>
            <Results data={data} updateData={updateData} />
            <p className={styles.hint}>
                При нескольких попытках правильные ответы и разбор вопросов
                можно увидеть только после окончательного завершения теста.
                Разбор относится к засчитанной попытке.
            </p>
            <label className={styles.message}>
                Сообщение после завершения
                <textarea rows={4} name="completion_message"
                    value={data.completion_message} onChange={change} />
            </label>
        </div>
    )
}
