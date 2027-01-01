import React from "react"
import Button from '../../Button'
import Charts from '../Charts'
import Metric from '../Metric'
import Selection from './Selection'
import { getDashboard } from './helpers'
import styles from './Dashboard.module.css'

export default function Dashboard({ analytics }) {
    const { data, applied, openDetails, details, page } = analytics
    const [selected, setSelected] = React.useState(null)
    const prepare = () => getDashboard(data, applied)
    const report = React.useMemo(prepare, [data, applied])
    if (!report) {
        return null
    }

    const { messages, cards, charts } = report
    const notes = messages.map(text => <span key={text}>{text}</span>)
    const { previous, next, label } = report.page ?? {}
    const back = () => page(previous)
    const forward = () => page(next)
    const first = previous == null
    const last = next == null
    const single = first && last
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
            <div className={styles.charts}>
                {charts.map(chart => (
                    <Charts key={chart.id} chart={chart}
                        analytics={analytics} select={select} />
                ))}
            </div>
            <div hidden={single} className={styles.pages}>
                <span role="status">{label}</span>
                <Button type="button" disabled={first} onClick={back}>
                    Назад
                </Button>
                <Button type="button" disabled={last} onClick={forward}>
                    Далее
                </Button>
            </div>
            {selection}
        </div>
    )
}
