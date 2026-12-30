import React from "react"
import CardField from '../../../RecordCard/CardField'
import Select from '../../../Select'
import { getTestStatusLabels } from '../../helpers'
import styles from './GeneralFields.module.css'

export default function GeneralFields({ card, update }) {
    const fields = { card, update }
    const labels = getTestStatusLabels()
    const statuses = Object.entries(labels)
    const options = statuses.map(([value, label]) => (
        <option key={value} value={value}>{label}</option>
    ))
    const open = card.access_mode === 'open'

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
                <CardField {...fields} name="passing_percent"
                    label="Проходной балл (%)" />
            </div>
            <label className={styles.access}>
                <input type="checkbox" name="access_mode"
                    checked={open} onChange={setAccess} />
                Открытый тест (самостоятельное назначение)
            </label>
        </>
    )
}
