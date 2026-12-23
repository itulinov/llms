import React from "react"
import Button from '../../Button'
import styles from './UsageRow.module.css'

export default function UsageRow({ item, statuses, open }) {
    const code = item.code || '—'
    const status = statuses[item.status] ?? item.status
    const source = item.points_source === 'test' ? 'Из теста' : 'Из вопроса'
    const show = event => open(item.id, event.currentTarget)

    return (
        <tr>
            <td title={code}>{code}</td>
            <td title={item.name}>
                <Button type="button" className={styles.link} onClick={show}>
                    {item.name}
                </Button>
            </td>
            <td title={item.section_name}>{item.section_name}</td>
            <td className={styles.points}>{item.points}</td>
            <td>{source}</td>
            <td>{status}</td>
        </tr>
    )
}
