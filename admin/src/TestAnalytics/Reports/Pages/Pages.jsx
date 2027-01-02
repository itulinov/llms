import React from "react"
import Button from '../../../Button'
import Pagination from '../../../TestResults/ResultCard/Protocol/Pagination'
import styles from './Pages.module.css'

export default function Pages({ table, move }) {
    if (table.missing) {
        const first = () => move(0)
        return (
            <div className={styles.stale} role="status">
                Состав отчёта изменился. На этой странице больше нет строк.
                <Button type="button" onClick={first}>К первой странице</Button>
            </div>
        )
    }

    return (
        <Pagination request={table.request} show={move} label="Строк в отчёте" />
    )
}
