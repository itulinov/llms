import React from "react"
import styles from './RecordCell.module.css'
import { getCellValue } from '../helpers'

export default function RecordCell(props) {
    const { entity, field, index, row, description } = props
    if (entity === 'questions' && field === 'title') {
        return (
            <td className={styles.root} title={row.title}>
                <span title={description}>
                    <svg className={styles.indicator} data-status={row.status}
                        role="img" aria-label={description} width="8" height="8">
                        <circle cx="4" cy="4" r="4" />
                    </svg>
                </span>
                <span>{row.title}</span>
            </td>
        )
    }

    if (index === 0) {
        return (
            <td className={styles.root} title={row[field]}>
                <span>{row[field]}</span>
            </td>
        )
    }

    const value = getCellValue(entity, field, row[field])
    return <td className={styles.root} title={value}>{value}</td>
}
