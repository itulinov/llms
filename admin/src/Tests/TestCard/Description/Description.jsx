import React from "react"
import styles from './Description.module.css'

export default function Description({ data, updateData }) {
    function change(event) {
        const { name, value } = event.target
        updateData({ [name]: value })
    }

    return (
        <div className={styles.fields}>
            <label>
                Описание теста
                <textarea rows={6} name="description"
                    value={data.description} onChange={change} />
            </label>
            <label>
                Инструкция перед началом прохождения
                <textarea rows={6} name="instructions"
                    value={data.instructions} onChange={change} />
            </label>
            <label>
                Сообщение после завершения
                <textarea rows={4} name="completion_message"
                    value={data.completion_message} onChange={change} />
            </label>
        </div>
    )
}
