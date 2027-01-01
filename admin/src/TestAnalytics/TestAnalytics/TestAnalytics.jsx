import React from "react"
import Button from '../../Button'
import Dashboard from '../Dashboard'
import Filters from '../Filters'
import Choice from '../Filters/Choice'
import { getReportLabels } from '../Filters/fields'
import Applied from './Applied'
import styles from './TestAnalytics.module.css'

export default function TestAnalytics({ model }) {
    const { analytics, scroll, entity, fallbackFocus } = model
    const { applied, selectReport, notice, busy, error, retry } = analytics
    const container = React.useRef(null)
    React.useLayoutEffect(() => {
        container.current.scrollTop = scroll.current[entity]?.top ?? 0
    }, [entity, scroll])

    function remember(event) {
        scroll.current[entity] = { top: event.currentTarget.scrollTop }
    }

    const labels = getReportLabels()
    const value = applied.report
    if (value === 'distribution') {
        labels.distribution = 'Распределение ответов'
    }
    if (value === 'events') {
        labels.events = 'История отправок'
    }
    const field = { label: 'Отчёт', name: 'report', value, labels }
    const navigate = (name, value) => selectReport(value)
    const openRecord = model.openAnalyticsRecord
    const dashboard = { ...analytics, openRecord, fallbackFocus }
    const ready = !busy
    const success = !error
    const noNotice = !notice

    return (
        <section ref={container} data-list-scroll onScroll={remember}
            className={styles.root} aria-label="Аналитика тестирования">
            <header className={styles.header}>
                <h1>Аналитика</h1>
                <Choice field={field} update={navigate} control={fallbackFocus} />
            </header>
            <Filters model={model} />
            <p role="status" hidden={noNotice}>{notice}</p>
            <Applied analytics={analytics} />
            <p role="status" hidden={ready}>Загружаем отчёт…</p>
            <div role="alert" hidden={success}>
                {error?.message}
                <Button onClick={retry}>Повторить</Button>
            </div>
            <Dashboard analytics={dashboard} />
        </section>
    )
}
