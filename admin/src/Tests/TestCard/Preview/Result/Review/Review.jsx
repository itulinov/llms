import React from "react"
import { getReview } from '../helpers'
import Conditions from './Conditions'
import styles from './Review.module.css'

export default function Review({ row }) {
    const { outcome, ...answers } = getReview(row)
    const title = row.explanation ? 'Объяснение правильного ответа' : ''

    return (
        <article className={styles.review}>
            <h4>{row.content}</h4>
            <p>{outcome}</p>
            <Conditions {...answers} />
            <p className={styles.feedback}>{row.feedback}</p>
            <p className={styles.title}>{title}</p>
            <p>{row.explanation}</p>
        </article>
    )
}
