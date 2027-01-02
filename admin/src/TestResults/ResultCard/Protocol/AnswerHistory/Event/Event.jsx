import React from "react"
import styles from './Event.module.css'

export default function Event({ row, sequence: selected }) {
    const { sequence, action, time, answer, grade, points } = row
    const title = 'Событие №' + sequence
    const current = selected === sequence
    const article = React.useRef(null)
    React.useLayoutEffect(() => {
        if (current) {
            article.current.scrollIntoView({ block: 'center' })
        }
    }, [current])

    return (
        <article ref={article} aria-current={current}
            className={styles.event} aria-label={title}>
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
