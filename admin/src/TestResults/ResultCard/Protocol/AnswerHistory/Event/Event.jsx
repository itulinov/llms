import React from "react"
import styles from './Event.module.css'

export default function Event({ row }) {
    const { sequence, action, time, answer, grade, points } = row
    const title = 'Событие №' + sequence

    return (
        <article className={styles.event} aria-label={title}>
            <div>
                <strong>{title}</strong>
                <span>{action}</span>
                <span>{time}</span>
            </div>
            <p>{answer}</p>
            <div>
                <span>{grade}</span>
                <span>{points}</span>
            </div>
        </article>
    )
}
