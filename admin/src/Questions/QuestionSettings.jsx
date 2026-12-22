import React from "react"
import { getQuestionFlagsByType } from './helpers'
import styles from './QuestionSettings.module.css'

export default function QuestionSettings({ card, updateData }) {
    const { data } = card
    const { feedback, comment } = data
    const { group, labels } = getQuestionFlagsByType(card.type)
    const options = Object.entries(labels)
    const flags = options.map(([name, label]) => (
        <label key={name} className={styles.flag}>
            <input type="checkbox" name={name} checked={data[group][name]}
                onChange={changeFlag} />
            {label}
        </label>
    ))

    function changeFlag(event) {
        const { name, checked } = event.target
        updateData({ [group]: { ...data[group], [name]: checked } })
    }

    function changeFeedback(event) {
        const { name, value } = event.target
        updateData({ feedback: { ...feedback, [name]: value } })
    }

    function changeComment(event) {
        updateData({ comment: event.target.value })
    }

    return (
        <div className={styles.root}>
            {flags}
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
            <label>
                Комментарий
                <textarea rows={6} name="comment" value={comment}
                    onChange={changeComment} />
            </label>
        </div>
    )
}
