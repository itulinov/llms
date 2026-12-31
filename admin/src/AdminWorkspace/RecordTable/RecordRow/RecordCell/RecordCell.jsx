import React from "react"
import styles from './RecordCell.module.css'
import { getCellValue, getIndicatorByField } from '../helpers'

export default function RecordCell(props) {
    const { entity, field, index, row, description } = props
    const question = entity === 'questions' && field === 'title'
    const indicator = getIndicatorByField(entity, field, row)
    if (question || indicator) {
        const value = question ? row.title : getCellValue(entity, field, row)
        const label = question ? description : value
        const status = question ? row.status : indicator
        const hideText = !question
        return (
            <td className={styles.root} title={value}>
                <span title={label}>
                    <svg className={styles.indicator} data-status={status}
                        role="img" aria-label={label} width="8" height="8">
                        <circle cx="4" cy="4" r="4" />
                    </svg>
                </span>
                <span aria-hidden={hideText}>{value}</span>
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

    const value = getCellValue(entity, field, row)
    return <td className={styles.root} title={value}>{value}</td>
}
