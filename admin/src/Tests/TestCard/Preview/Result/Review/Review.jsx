import React from "react"
import { getReview } from '../helpers'
import styles from './Review.module.css'

export default function Review({ row }) {
    const { outcome, actual, correct } = getReview(row)
    const answers = row.correct_answers && (
        <dl>
            <dt>Ваш ответ</dt>
            <dd>{actual}</dd>
            <dt>Правильный ответ</dt>
            <dd>{correct}</dd>
        </dl>
    )

    return (
        <article className={styles.review}>
            <h4>{row.content}</h4>
            <p>{outcome}</p>
            {answers}
            <p className={styles.feedback}>{row.feedback}</p>
        </article>
    )
}
