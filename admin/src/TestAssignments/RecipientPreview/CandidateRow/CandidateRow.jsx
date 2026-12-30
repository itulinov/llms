import React from "react"
import Button from '../../../Button'
import { getCandidateDetails } from '../helpers'
import styles from './CandidateRow.module.css'

export default function CandidateRow({ row, exclude }) {
    const { matched, decision, reason, warning } = getCandidateDetails(row)
    const position = row.position_name ?? '—'
    const subdivision = row.subdivision_name ?? '—'
    const org = row.org_name ?? '—'
    const manual = row.exclusion_reason === 'excluded_by_admin'
    const hidden = row.decision === 'excluded' && !manual
    const action = manual ? 'Вернуть' : 'Исключить'
    const label = action + ' ' + row.collaborator_fullname
    const toggle = () => exclude(row)
    return (
        <tr className={styles.row}>
            <td>{row.collaborator_fullname}<span>{warning}</span></td>
            <td data-label="Должность">{position}</td>
            <td data-label="Подразделение">{subdivision}</td>
            <td data-label="Организация">{org}</td>
            <td data-label="Основания">{matched}</td>
            <td data-label="Решение">{decision}</td>
            <td data-label="Причина исключения">{reason}</td>
            <td>
                <Button type="button" onClick={toggle} aria-label={label}
                    hidden={hidden}>{action}</Button>
            </td>
        </tr>
    )
}
