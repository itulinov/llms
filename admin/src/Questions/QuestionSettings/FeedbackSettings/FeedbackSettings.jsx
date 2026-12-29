import React from "react"
import styles from './FeedbackSettings.module.css'

export default function FeedbackSettings({ data, updateData }) {
    const { feedback } = data
    const explanationHelp = 'Объяснение появится в разборе, только если ' +
        'включён показ результата, правильных ответов и обратной связи.'

    function changeText(event) {
        const { name, value } = event.target
        updateData({ [name]: value })
    }

    function changeFeedback(event) {
        const { name, value } = event.target
        updateData({ feedback: { ...feedback, [name]: value } })
    }

    return (
        <div className={styles.root}>
            <label>
                Подсказка
                <textarea rows={3} name="hint" value={data.hint}
                    onChange={changeText} />
            </label>
            <label>
                Обратная связь при правильном ответе
                <textarea rows={4} name="correct" value={feedback.correct}
                    onChange={changeFeedback} />
            </label>
            <label>
                Обратная связь при неправильном ответе
                <textarea rows={4} name="incorrect" value={feedback.incorrect}
                    onChange={changeFeedback} />
            </label>
            <div>
                <label>
                    Объяснение правильного ответа
                    <textarea rows={4} name="explanation"
                        value={feedback.explanation} onChange={changeFeedback}
                        aria-description={explanationHelp} />
                </label>
                <span className={styles.help}>{explanationHelp}</span>
            </div>
            <label>
                Комментарий
                <textarea rows={6} name="comment" value={data.comment}
                    onChange={changeText} />
            </label>
        </div>
    )
}
