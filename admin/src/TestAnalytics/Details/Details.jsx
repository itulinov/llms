import React from "react"
import Button from '../../Button'
import Pagination from '../../TestResults/ResultCard/Protocol/Pagination'
import Grid from './Grid'
import { getDetailSummary } from './helpers'
import styles from './Details.module.css'

export default function Details({ analytics }) {
    const { details, pageDetails } = analytics
    const { data, query, changed } = details
    if (!data) {
        return null
    }
    const { note, generated } = getDetailSummary(data)
    const rows = data.items
    const first = () => pageDetails(0)
    const request = { data, offset: query.offset }
    const missing = !rows.length && Boolean(query.offset)
    const empty = missing ? 'На этой странице больше нет записей.' :
        'Нет записей по этим фильтрам.'
    const controls = rows.length ? (
        <Pagination request={request} show={pageDetails}
            label="Записей в выборке" />
    ) : <p>{empty}</p>
    const available = !missing
    const stable = !changed && available
    const unavailable = details.busy || analytics.busy || !analytics.data

    return (
        <section className={styles.root} aria-label="Исходные записи">
            <p>{note}</p>
            <p role="status">
                <b hidden={stable}>Данные обновились. </b>{generated}
            </p>
            <Button type="button" aria-haspopup="dialog"
                disabled={unavailable} onClick={analytics.openExport}>
                Экспорт детализации
            </Button>
            {controls}
            <Button type="button" hidden={available} onClick={first}>
                К первой странице
            </Button>
            <Grid analytics={analytics} />
        </section>
    )
}
