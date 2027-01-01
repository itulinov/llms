import React from "react"
import Button from '../../Button'
import ChartTable from './ChartTable'
import Legend from './Legend'
import Plot from './Plot'
import styles from './Charts.module.css'

export default function Charts({ chart, select, analytics }) {
    const [table, setTable] = React.useState(false)
    const [line, setLine] = React.useState(null)
    const { title, legend, sortable, report } = chart
    const { applied, sortBy, selectReport } = analytics
    const toggle = () => setTable(!table)
    const mode = table ? 'Диаграмма' : 'Таблица'
    const sort = applied.sort
    const descending = sort?.field === 'difficulty' && sort.direction === 'desc'
    const direction = descending ? 'asc' : 'desc'
    const sortTitle = descending ? 'Сначала простые' : 'Сначала сложные'
    const order = () => sortBy({ field: 'difficulty', direction })
    const sortButton = sortable ? (
        <Button type="button" onClick={order}>{sortTitle}</Button>
    ) : null
    const open = () => selectReport(report)
    const link = report ? (
        <Button type="button" onClick={open}>Весь отчёт</Button>
    ) : null
    const body = table ? <ChartTable chart={chart} select={select} /> : (
        <>
            <Legend legend={legend} line={line} setLine={setLine} />
            <Plot chart={chart} select={select} line={line} />
        </>
    )

    return (
        <section className={styles.chart} aria-label={title}>
            <header>
                <h3>{title}</h3>
                {sortButton}
                {link}
                <Button type="button" onClick={toggle}>{mode}</Button>
            </header>
            {body}
        </section>
    )
}
