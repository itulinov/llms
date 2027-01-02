import React from "react"
import Input from '../../../Input'
import { getReportFields } from '../fields'
import { editCalendar, getCalendar, getTimezones } from '../period'
import Choice from '../Choice'
import styles from './Period.module.css'

export default function Period({ analytics }) {
    const { draft, edit } = analytics
    const { period, timezone } = draft
    const { from, to } = getCalendar(draft)
    const fields = getReportFields(draft)
    const labels = React.useMemo(() => getTimezones(timezone), [timezone])
    const zone = {
        name: 'timezone', label: 'Часовой пояс', value: timezone, labels
    }

    function update(name, value) {
        if (name === 'basis') {
            edit({ period: { ...period, basis: value } })
            return
        }
        edit({ [name]: value })
    }

    function calendar(name, value) {
        const next = editCalendar(draft, { [name]: value })
        edit(next)
    }

    const change = event => calendar(event.target.name, event.target.value)

    return (
        <>
            <label className={styles.date}>
                Начало периода
                <Input required type="date" name="from" value={from}
                    onChange={change} />
            </label>
            <label className={styles.date}>
                Конец периода включительно
                <Input required type="date" name="to" value={to}
                    onChange={change} />
            </label>
            <Choice field={zone} update={calendar} />
            {fields.map(field => (
                <Choice key={field.name} field={field} update={update} />
            ))}
        </>
    )
}
