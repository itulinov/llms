import React from "react"
import Charts from '../Charts'
import Metric from '../Metric'
import Reports from '../Reports'
import Selection from './Selection'
import { getDashboard } from './helpers'
import styles from './Dashboard.module.css'

export default function Dashboard({ analytics }) {
    const { data, openDetails, details } = analytics
    const [selected, setSelected] = React.useState(null)
    const report = React.useMemo(() => getDashboard(data), [data])
    const { messages = [], cards = [], charts = [] } = report ?? {}
    const notes = messages.map(text => <span key={text}>{text}</span>)
    const selection = details.query && selected
        ? <Selection analytics={analytics} row={selected} /> : null

    function select(row) {
        setSelected(row)
        openDetails(row.query)
    }

    return (
        <div className={styles.dashboard}>
            <div className={styles.notes}>{notes}</div>
            <div className={styles.cards}>
                {cards.map(card => (
                    <Metric key={card.metric.id} card={card} select={select} />
                ))}
            </div>
            <Reports analytics={analytics} select={select} />
            <div className={styles.charts}>
                {charts.map(chart => (
                    <Charts key={chart.id} chart={chart}
                        analytics={analytics} select={select} />
                ))}
            </div>
            {selection}
        </div>
    )
}
