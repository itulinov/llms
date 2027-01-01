import React from "react"
import Button from '../../Button'
import styles from './Metric.module.css'

export default function Metric({ card, select }) {
    const { name, value, ratio, basis, change, previous, formula, source } = card
    const unavailable = !card.query
    const choose = () => select(card)
    const label = name + ' · ' + value
    const noChange = !change
    const noRatio = !ratio

    return (
        <article className={styles.card} aria-label={name}>
            <h3>{name}</h3>
            <div className={styles.reading}>
                <Button type="button" disabled={unavailable}
                    aria-label={label} onClick={choose}>{value}</Button>
                <span hidden={noRatio}>{ratio}</span>
            </div>
            <span>{basis}</span>
            <span className={styles.change} hidden={noChange}>
                {change} к прошлому периоду
            </span>
            <details>
                <summary>Как рассчитано</summary>
                <p>{formula}</p>
                <p>Источник — {source}</p>
                <p>В выборке {card.sample} · Исключено {card.excluded}</p>
                <p>Прошлый период — {previous}</p>
            </details>
        </article>
    )
}
