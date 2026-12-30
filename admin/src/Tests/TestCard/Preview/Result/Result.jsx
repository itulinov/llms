import React from "react"
import Actions from './Actions'
import Attempt from './Attempt'
import Section from './Section'
import { getResultView } from './helpers'
import styles from './Result.module.css'

export default function Result({ player }) {
    if (!player.result) {
        return null
    }

    const { title, scores, sections, diagnostic } = getResultView(player.response)
    const number = player.creditedResult?.attempt_number
    const details = number && sections.length
        ? 'Результаты разделов за попытку ' + number
        : ''

    return (
        <section className={styles.result}>
            <div className={styles.summary}>
                <h2 tabIndex="-1">{title}</h2>
                <p>{diagnostic}</p>
                {scores.map(row => (
                    <Attempt key={row.label} row={row} />
                ))}
                <p>{player.result.completion_message}</p>
                <Actions player={player} />
            </div>
            <p className={styles.details}>{details}</p>
            {sections.map((section, index) => (
                <Section key={index} section={section} index={index} />
            ))}
        </section>
    )
}
