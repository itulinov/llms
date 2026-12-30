import React from "react"
import CardField from '../../../../RecordCard/CardField'
import Select from '../../../../Select'
import { getResultPolicies } from '../../../helpers'
import Flag from '../../Flag'
import styles from './RepeatOptions.module.css'

export default function RepeatOptions({ data, updateData, update }) {
    const { attempts } = data
    const disabled = Number(attempts.limit) === 1
    const flags = { group: 'attempts', data, updateData }
    const unit = attempts.interval_unit ?? 'seconds'
    const policies = getResultPolicies()
    const hideWarning = disabled || attempts.result_policy !== policies.last

    function change(event) {
        update(event.target.name, event.target.value)
    }

    return (
        <fieldset className={styles.options} disabled={disabled}
            aria-label="Повторное прохождение">
            <Flag {...flags} name="allow_after_pass"
                label="Разрешить улучшение успешного результата" />
            <div className={styles.fields}>
                <CardField card={attempts} update={update} name="interval_seconds"
                    label="Интервал между попытками" />
                <label className={styles.field}>
                    Единица времени
                    <Select name="interval_unit" value={unit} onChange={change}>
                        <option value="seconds">Секунды</option>
                        <option value="minutes">Минуты</option>
                        <option value="hours">Часы</option>
                        <option value="days">Дни</option>
                    </Select>
                </label>
                <label className={styles.field}>
                    Засчитываемый результат
                    <Select name="result_policy" value={attempts.result_policy}
                        onChange={change}>
                        <option value={policies.best}>Лучшая попытка</option>
                        <option value={policies.last}>Последняя попытка</option>
                    </Select>
                </label>
            </div>
            <p className={styles.warning} hidden={hideWarning}>
                Последняя попытка может ухудшить результат. Если разрешено
                улучшение после успеха, неудачная пересдача отменит зачёт.
            </p>
            <Flag {...flags} name="reselect_questions"
                label="Заново выбирать случайные вопросы" />
        </fieldset>
    )
}
