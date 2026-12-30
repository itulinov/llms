import React from "react"
import Select from '../../../Select'
import Flag from '../Flag'
import QuestionMap from '../QuestionMap'
import { getOverrideByValue } from '../SectionSettings/Navigation/helpers'
import styles from './NavigationSettings.module.css'

export default function NavigationSettings({ data, updateData }) {
    const flags = { group: 'navigation', data, updateData }
    const { navigation } = data

    function change(event) {
        const { name, value } = event.target
        const next = getOverrideByValue(value)
        updateData({ navigation: { ...navigation, [name]: next } })
    }

    return (
        <div className={styles.settings}>
            <label className={styles.mode}>
                Переход между вопросами
                <Select name="mode" value={navigation.mode} onChange={change}>
                    <option value="sequential">Последовательно</option>
                    <option value="free">Свободно в пределах раздела</option>
                </Select>
            </label>
            <Flag {...flags} name="allow_back"
                label="Разрешить возврат к предыдущим вопросам" />
            <Flag {...flags} name="allow_skip"
                label="Разрешить пропуск вопросов" />
            <QuestionMap navigation={navigation} onChange={change} />
            <p className={styles.hint}>
                В автоматическом режиме карта видна только при свободном
                переходе. На ней можно выбрать доступный вопрос раздела.
                При последовательном переходе карта лишь показывает состояние
                вопросов. Она не меняет правила возврата и пропуска.
            </p>
        </div>
    )
}
