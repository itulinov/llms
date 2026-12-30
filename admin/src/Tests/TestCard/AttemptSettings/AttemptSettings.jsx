import React from "react"
import CardField from '../../../RecordCard/CardField'
import DeadlinePolicy from './DeadlinePolicy'
import RepeatOptions from './RepeatOptions'
import styles from './AttemptSettings.module.css'

export default function AttemptSettings({ card, update, updateData }) {
    const { data } = card
    const { attempts } = data
    const fields = { card, update }

    function changeAttempt(name, value) {
        const next = { ...attempts, [name]: value }
        if (next.interval_unit === 'seconds') {
            delete next.interval_unit
        }
        updateData({ attempts: next })
    }

    return (
        <div className={styles.settings}>
            <fieldset className={styles.group}>
                <legend>Попытки прохождения</legend>
                <CardField card={attempts} update={changeAttempt} name="limit"
                    label="Количество попыток" />
                <RepeatOptions data={data} updateData={updateData}
                    update={changeAttempt} />
                <p className={styles.hint}>
                    Первая попытка входит в лимит. Чтобы настроить повторное
                    прохождение, укажите хотя бы две попытки. Начать следующую
                    можно после заданного интервала и до конца срока прохождения.
                    После успеха нужно также разрешить улучшение результата.
                </p>
            </fieldset>
            <fieldset className={styles.group}>
                <legend>Время и сроки</legend>
                <div className={styles.limits}>
                    <CardField {...fields} name="time_limit_minutes"
                        label="Длительность (мин.)" />
                    <CardField {...fields} name="completion_period_days"
                        label="Срок прохождения (дн.)" />
                    <CardField {...fields} name="result_validity_days"
                        label="Срок действия результата (дн.)" />
                </div>
                <DeadlinePolicy value={data.deadline_policy}
                    updateData={updateData} />
            </fieldset>
        </div>
    )
}
