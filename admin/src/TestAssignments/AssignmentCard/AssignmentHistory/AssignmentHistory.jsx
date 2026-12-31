import React from "react"
import ListEnd from '../../../ListEnd'
import { useInfiniteList } from '../../../useInfiniteList'
import { parseHistory } from '../helpers'
import HistoryEntry from './HistoryEntry'
import styles from './AssignmentHistory.module.css'

function historyTotal(page) {
    return page.total
}

export default function AssignmentHistory({ model, onOpen }) {
    const { saved, onUnauthorized } = model
    const path = 'test-assignments/' + saved.id + '/history'
    const list = useInfiniteList(path, {
        revision: saved.revision, parse: parseHistory, onUnauthorized,
        getPageInfo: historyTotal
    })
    const hideEmpty = list.busy || Boolean(list.error) || list.items.length > 0

    return (
        <section className={styles.history} aria-label="История изменений">
            <p hidden={hideEmpty}>Записей об операциях нет.</p>
            {list.items.map(row => (
                <HistoryEntry key={row.id} row={row} onOpen={onOpen} />
            ))}
            <ListEnd list={list} inCard />
        </section>
    )
}
