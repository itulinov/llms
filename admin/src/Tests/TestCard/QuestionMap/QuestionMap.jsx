import React from "react"
import Select from '../../../Select'
import styles from './QuestionMap.module.css'

export default function QuestionMap({ navigation, onChange, inherit }) {
    const value = navigation.show_question_map ?? ''
    const fallback = inherit ? 'Наследовать' : 'Автоматически'

    return (
        <label className={styles.map}>
            Показывать карту вопросов
            <Select name="show_question_map" value={value} onChange={onChange}>
                <option value="">{fallback}</option>
                <option value="true">Показывать</option>
                <option value="false">Скрывать</option>
            </Select>
        </label>
    )
}
