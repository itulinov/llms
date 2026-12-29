import React from "react"
import Button from '../../../../Button'
import { formatVersionDate } from '../helpers'
import styles from './VersionRow.module.css'

export default function VersionRow({ row, actions }) {
    const latest = row.is_latest && !actions.outdated
    const current = latest ? 'true' : undefined
    const label = latest ? ' (последняя)' : ''
    const date = formatVersionDate(row.published_at)
    const source = row.restored_from_version ?? '—'
    const view = event => actions.view(row, event.currentTarget)
    const restore = event => actions.onRestore(row, event.currentTarget)

    return (
        <tr className={styles.row} aria-current={current}>
            <td data-label="Версия">
                <span><strong>{row.version}</strong>{label}</span>
            </td>
            <td data-label="Дата публикации">
                <time dateTime={row.published_at}>{date}</time>
            </td>
            <td data-label="Автор">{row.published_by_login}</td>
            <td data-label="Редакция теста">{row.source_revision}</td>
            <td data-label="Восстановлена из версии">{source}</td>
            <td>
                <Button type="button" onClick={view} aria-haspopup="dialog">
                    Просмотр
                </Button>
                <Button type="button" hidden={row.is_latest} onClick={restore}
                    aria-haspopup="dialog">
                    Восстановить
                </Button>
            </td>
        </tr>
    )
}
