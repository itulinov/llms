import React from "react"
import Button from '../../../../Button'
import Input from '../../../../Input'
import { getBoundaryPath } from '../../../gradingScale'
import styles from './BoundaryRow.module.css'

export default function BoundaryRow({ row, index, edit, remove }) {
    const path = getBoundaryPath(index)
    const percent = path + '.percent'
    const grade = path + '.grade'
    const number = index + 1
    const percentLabel = 'Процент от, граница ' + number
    const gradeLabel = 'Оценка, граница ' + number
    const removeLabel = 'Удалить границу ' + number
    const changePercent = event => edit(index, 'percent', event.target.value)
    const changeGrade = event => edit(index, 'grade', event.target.value)
    const removeRow = () => remove(index)

    return (
        <tr className={styles.row}>
            <td>
                <Input name={percent} inputMode="decimal" value={row.percent}
                    aria-label={percentLabel} onChange={changePercent} />
            </td>
            <td>
                <Input name={grade} value={row.grade}
                    aria-label={gradeLabel} onChange={changeGrade} />
            </td>
            <td>
                <Button type="button" aria-label={removeLabel}
                    title={removeLabel} onClick={removeRow}>
                    <svg viewBox="0 0 24 24" width="17" height="17"
                        aria-hidden="true" fill="none" stroke="currentColor"
                        strokeWidth="1.7" strokeLinecap="round">
                        <path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15" />
                        <path d="M10 10v7m4-7v7" />
                    </svg>
                </Button>
            </td>
        </tr>
    )
}
