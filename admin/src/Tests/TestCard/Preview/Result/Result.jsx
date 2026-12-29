import React from "react"
import Button from '../../../../Button'
import Score from './Score'
import Section from './Section'
import styles from './Result.module.css'

export default function Result({ result, begin, busy }) {
    const sections = result.sections ?? []

    return (
        <section className={styles.result}>
            <div className={styles.summary}>
                <h2 tabIndex="-1">Результат предпросмотра</h2>
                <Score result={result} />
                <p>{result.completion_message}</p>
                <Button type="button" onClick={begin} disabled={busy}>
                    Пройти ещё раз
                </Button>
            </div>
            {sections.map((section, index) => (
                <Section key={index} section={section} index={index} />
            ))}
        </section>
    )
}
