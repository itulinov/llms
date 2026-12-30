import React from "react"
import Flag from '../../Flag'
import styles from './Results.module.css'

export default function Results({ data, updateData }) {
    const results = { group: 'results', data, updateData }
    const disabled = !data.results.show_result

    return (
        <fieldset className={styles.results}>
            <legend>Результаты</legend>
            <Flag {...results} name="show_result"
                label="Показывать результат после завершения" />
            <fieldset className={styles.details} disabled={disabled}
                aria-label="Состав результата">
                <Flag {...results} name="show_points"
                    label="Показывать набранные баллы" />
                <Flag {...results} name="show_percent"
                    label="Показывать процент выполнения" />
                <Flag {...results} name="show_grade"
                    label="Показывать оценку по шкале" />
                <Flag {...results} name="show_correct_answers"
                    label="Показывать правильные ответы" />
                <Flag {...results} name="show_feedback"
                    label="Показывать обратную связь по вопросам" />
            </fieldset>
        </fieldset>
    )
}
