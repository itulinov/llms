import React from "react"
import { describeFilters } from '../../Filters/helpers'
import { describePeriod } from '../../Filters/period'
import { getReportFields } from '../../Filters/fields'
import styles from './Applied.module.css'

export default function Applied({ analytics }) {
    const { applied, appliedChoices, data } = analytics
    const { report, filters, timezone } = applied
    const active = describeFilters(filters, appliedChoices, report, timezone)
    const { range, generated } = describePeriod(applied, data?.server_time)
    const fields = getReportFields(applied)
    const parts = fields.map(field => field.labels[field.value])
    const settings = parts.join(' · ')
    const waiting = !data
    const items = active.map(text => <li key={text}>{text}</li>)

    return (
        <section aria-label="Применённые фильтры" className={styles.root}>
            <div>
                <strong>{range} · {timezone}</strong>
                <span hidden={waiting}>Сформировано {generated}</span>
            </div>
            <p>{settings}</p>
            <strong>Активные фильтры ({active.length})</strong>
            <ul>{items}</ul>
        </section>
    )
}
