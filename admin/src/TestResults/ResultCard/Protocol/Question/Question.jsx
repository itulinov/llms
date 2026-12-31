import React from "react"
import Details from './Details'
import { getQuestionSummary } from './helpers'
import styles from './Question.module.css'

export default function Question({ row, labels, model }) {
    const { selectQuestion, itemId } = model
    const expanded = row.item_id === itemId
    const next = expanded ? null : row.item_id
    const toggle = () => selectQuestion(next)
    const summary = getQuestionSummary(row, labels)
    const { title, type, location, state, points } = summary
    const hideExpiry = !row.time_expired
    const button = React.useRef(null)

    React.useLayoutEffect(() => {
        if (expanded) {
            button.current.scrollIntoView({ block: 'nearest' })
        }
    }, [expanded])

    return (
        <article className={styles.question} aria-label={title}>
            <h3>
                <button type="button" ref={button} className={styles.toggle}
                    aria-expanded={expanded} onClick={toggle}>
                    <span className={styles.line}>
                        <strong>{title}</strong>
                        <span>{type}</span>
                        <span>{location}</span>
                    </span>
                    <span className={styles.content}>{row.content}</span>
                    <span className={styles.line}>
                        <strong data-correct={row.is_correct}>{state}</strong>
                        <span>{points}</span>
                        <span hidden={hideExpiry} className={styles.expiry}>
                            Время ответа истекло
                        </span>
                    </span>
                </button>
            </h3>
            <Details expanded={expanded} row={row} model={model} />
        </article>
    )
}
