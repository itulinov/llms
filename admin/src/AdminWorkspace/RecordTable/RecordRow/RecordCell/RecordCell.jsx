import React from 'react'
import styles from './RecordCell.module.css'
import { getCellValue } from '../helpers'

export default function RecordCell({ field, index, row }) {
    if (index === 0) {
        return (
            <td className={styles.root}>
                <span>{row[field]}</span>
            </td>
        )
    }
    const value = getCellValue(field, row[field])
    return <td className={styles.root}>{value}</td>
}
