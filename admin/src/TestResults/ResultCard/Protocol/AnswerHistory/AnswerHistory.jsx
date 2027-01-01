import React from "react"
import Button from '../../../../Button'
import CardMessage from '../../../../RecordCard/CardMessage'
import Pagination from '../Pagination'
import Event from './Event'
import { getAnswerHistory } from './helpers'
import styles from './AnswerHistory.module.css'

export default function AnswerHistory({ model }) {
    const { events, question, showEvents } = model
    const { data, busy, error, retry } = events
    const rows = getAnswerHistory(question, data)
    const hideEmpty = data?.total !== 0
    const hideRetry = !error
    const status = busy ? 'Загрузка истории ответов…' : ''

    return (
        <section className={styles.history} aria-label="История ответов">
            <h4>История ответов</h4>
            <CardMessage error={error} status={status} inline />
            <Button hidden={hideRetry} onClick={retry}>
                Повторить загрузку истории
            </Button>
            <Pagination request={events} show={showEvents} label="Событий" />
            <p hidden={hideEmpty}>Событий ответа нет.</p>
            {rows.map(row => (
                <Event key={row.sequence} row={row} sequence={model.sequence} />
            ))}
        </section>
    )
}
