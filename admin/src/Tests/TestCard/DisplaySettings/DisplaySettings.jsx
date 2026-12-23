import React from "react"
import Select from '../../../Select'
import DeadlinePolicy from './DeadlinePolicy'
import Flag from './Flag'
import Results from './Results'
import styles from './DisplaySettings.module.css'

export default function DisplaySettings({ data, updateData }) {
    const navigation = { group: 'navigation', data, updateData }
    const display = { group: 'display', data, updateData }

    function changeMode(event) {
        const mode = event.target.value
        updateData({ navigation: { ...data.navigation, mode } })
    }

    return (
        <div className={styles.grid}>
            <fieldset>
                <legend>Навигация</legend>
                <label className={styles.mode}>
                    Переход между вопросами
                    <Select name="mode" value={data.navigation.mode}
                        onChange={changeMode}>
                        <option value="sequential">Последовательно</option>
                        <option value="free">Свободно в пределах раздела</option>
                    </Select>
                </label>
                <Flag {...navigation} name="allow_back"
                    label="Разрешить возврат к предыдущим вопросам" />
                <Flag {...navigation} name="allow_skip"
                    label="Разрешить пропуск вопросов" />
            </fieldset>
            <fieldset>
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
            <Results data={data} updateData={updateData} />
            <DeadlinePolicy value={data.deadline_policy}
                updateData={updateData} />
        </div>
    )
}
