import React from "react"
import Select from '../../../../Select'
import QuestionMap from '../../QuestionMap'
import { getEffectiveNavigation } from '../../../sections'
import { getNavigationTextBySettings, getOverrideByValue } from './helpers'
import styles from './Navigation.module.css'

export default function Navigation({ parent, overrides, update }) {
    const effective = getEffectiveNavigation(parent, overrides)
    const description = getNavigationTextBySettings(effective)
    const map = effective.show_question_map
        ? 'Карта вопросов видна.'
        : 'Карта вопросов скрыта.'
    const mode = overrides.mode ?? ''
    const back = overrides.allow_back ?? ''
    const skip = overrides.allow_skip ?? ''

    function change(event) {
        const { name, value } = event.target
        const override = getOverrideByValue(value)
        update({ ...overrides, [name]: override })
    }

    return (
        <fieldset className={styles.group}>
            <legend>Навигация в разделе</legend>
            <label>
                Переход между вопросами
                <Select name="mode" value={mode} onChange={change}>
                    <option value="">Наследовать</option>
                    <option value="sequential">Последовательно</option>
                    <option value="free">Свободно в пределах раздела</option>
                </Select>
            </label>
            <label>
                Возврат к предыдущим вопросам
                <Select name="allow_back" value={back} onChange={change}>
                    <option value="">Наследовать</option>
                    <option value="true">Разрешить</option>
                    <option value="false">Запретить</option>
                </Select>
            </label>
            <label>
                Пропуск вопросов
                <Select name="allow_skip" value={skip} onChange={change}>
                    <option value="">Наследовать</option>
                    <option value="true">Разрешить</option>
                    <option value="false">Запретить</option>
                </Select>
            </label>
            <QuestionMap navigation={overrides} onChange={change} inherit />
            <div className={styles.summary} aria-live="polite">
                {description} {map}
            </div>
        </fieldset>
    )
}
