import React from "react"
import styles from './UsageRow.module.css'

export default function UsageRow({ item, statuses }) {
    const code = item.code || '—'
    const status = statuses[item.status] ?? item.status
    const source = item.points_source === 'test' ? 'Из теста' : 'Из вопроса'

    return (
        <tr>
            <td title={code}>{code}</td>
            <td title={item.name}>{item.name}</td>
            <td title={item.section_name}>{item.section_name}</td>
            <td className={styles.points}>{item.points}</td>
            <td>{source}</td>
            <td>{status}</td>
        </tr>
    )
}
