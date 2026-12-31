import React from "react"
import ListEnd from '../../../ListEnd'
import { useInfiniteList } from '../../../useInfiniteList'
import RecordFields from '../RecordFields'
import { getHistoryInfo, parseHistory } from '../helpers'
import HistoryEntry from './HistoryEntry'
import styles from './AssignmentHistory.module.css'

export default function AssignmentHistory({ model, onOpen }) {
    const { saved, onUnauthorized } = model
    const path = 'test-assignments/' + saved.id + '/history'
    const list = useInfiniteList(path, {
        revision: saved.revision, parse: parseHistory, onUnauthorized,
        getPageInfo: getHistoryInfo
    })
    const fields = list.info
    const legacy = fields && (
        <article className={styles.legacy}>
            <h3>Аннулирование по данным назначения</h3>
            <RecordFields fields={fields} />
        </article>
    )
    const hasEntries = Boolean(fields || list.items.length)
    const hideEmpty = list.busy || Boolean(list.error) || hasEntries

    return (
        <section className={styles.history} aria-label="История изменений">
            {legacy}
            <p hidden={hideEmpty}>Записей об операциях нет.</p>
            {list.items.map(row => (
                <HistoryEntry key={row.id} row={row} onOpen={onOpen} />
            ))}
            <ListEnd list={list} inCard />
        </section>
    )
}
