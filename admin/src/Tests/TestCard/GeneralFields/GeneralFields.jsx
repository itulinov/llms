import React from "react"
import CardField from '../../../RecordCard/CardField'
import Select from '../../../Select'
import { formatTestPublication, getTestStatusLabels } from '../../helpers'
import styles from './GeneralFields.module.css'

export default function GeneralFields({ card, saved, update }) {
    const fields = { card, update }
    const labels = getTestStatusLabels()
    const statuses = Object.entries(labels)
    const options = statuses.map(([value, label]) => (
        <option key={value} value={value}>{label}</option>
    ))
    const open = card.access_mode === 'open'
    const publication = formatTestPublication(saved)

    function change(event) {
        update('status', event.target.value)
    }

    function setAccess(event) {
        const mode = event.target.checked ? 'open' : 'assigned'
        update('access_mode', mode)
    }

    return (
        <>
            <div className={styles.group}>
                <CardField {...fields} name="code" label="Код" />
                <CardField {...fields} name="name"
                    label="Название" wide required />
                <label>
                    Статус
                    <Select name="status" value={card.status} onChange={change}>
                        {options}
                    </Select>
                </label>
            </div>
            <div className={styles.limits}>
                <CardField {...fields} name="passing_percent"
                    label="Проходной балл (%)" />
                <CardField {...fields} name="time_limit_minutes"
                    label="Длительность (мин.)" />
                <CardField {...fields} name="completion_period_days"
                    label="Срок прохождения (дн.)" />
                <CardField {...fields} name="result_validity_days"
                    label="Срок действия результата (дн.)" />
            </div>
            <label className={styles.access}>
                <input type="checkbox" name="access_mode"
                    checked={open} onChange={setAccess} />
                Открытый тест (самостоятельное назначение)
            </label>
            <dl className={styles.publication}>
                <dt>Последняя публикация</dt>
                <dd>{publication}</dd>
            </dl>
        </>
    )
}
