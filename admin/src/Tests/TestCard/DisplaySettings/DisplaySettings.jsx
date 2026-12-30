import React from "react"
import Flag from '../Flag'
import styles from './DisplaySettings.module.css'

export default function DisplaySettings({ data, updateData }) {
    const display = { group: 'display', data, updateData }

    return (
        <fieldset className={styles.display}>
            <legend>Интерфейс прохождения</legend>
            <Flag {...display} name="show_section_name"
                label="Показывать название раздела" />
            <Flag {...display} name="show_question_number"
                label="Показывать номер вопроса" />
            <Flag {...display} name="show_progress"
                label="Показывать прогресс прохождения" />
            <Flag {...display} name="show_timer"
                label="Показывать оставшееся время при наличии ограничения" />
        </fieldset>
    )
}
