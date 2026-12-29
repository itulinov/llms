import React from "react"
import Score from '../Score'
import Review from '../Review'
import styles from './Section.module.css'

export default function Section({ section, index }) {
    const name = section.name ?? 'Раздел ' + (index + 1)
    const review = section.review ?? []

    return (
        <section className={styles.section}>
            <h3>{name}</h3>
            <Score result={section} section />
            {review.map(row => (
                <Review key={row.item_id} row={row} />
            ))}
        </section>
    )
}
