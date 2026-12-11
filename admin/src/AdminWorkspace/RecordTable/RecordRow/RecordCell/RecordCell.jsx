import React from 'react'
import styles from './RecordCell.module.css'
import { getCellValue } from '../helpers'

export default function RecordCell({ field, index, row }) {
    const value = index === 0 ? row[field] : getCellValue(field, row[field])
    const content = index === 0 ? <span>{value}</span> : value
    return <td className={styles.root} title={value}>{content}</td>
}
