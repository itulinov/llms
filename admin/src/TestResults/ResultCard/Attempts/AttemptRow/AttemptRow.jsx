import React from "react"
import { displayTime } from '../../../../TestAssignments/AssignmentCard/helpers'
import { getResultValueByField } from '../../../helpers'
import { getAttemptTitle } from '../../helpers'
import styles from './AttemptRow.module.css'

export default function AttemptRow({ row, attemptId, selectAttempt }) {
    const active = row.id === attemptId
    const select = () => selectAttempt(row.id)
    const title = getAttemptTitle(row)
    const date = displayTime(row.started_at)
    const points = getResultValueByField('score', row)
    const percent = getResultValueByField('score_percent', row)
    const outcome = getResultValueByField('is_passed', row)
    const button = React.useRef(null)

    React.useLayoutEffect(() => {
        if (active) {
            button.current.scrollIntoView({ block: 'nearest' })
        }
    }, [active])

    return (
        <button ref={button} type="button" className={styles.row}
            aria-pressed={active} onClick={select}>
            <strong>{title}</strong>
            <time dateTime={row.started_at}>{date}</time>
            <span>{points} · {percent}</span>
            <span>{outcome}</span>
        </button>
    )
}
