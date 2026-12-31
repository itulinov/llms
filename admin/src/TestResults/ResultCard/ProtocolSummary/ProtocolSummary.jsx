import React from "react"
import Button from '../../../Button'
import { getResultPages } from '../../helpers'
import { getAttemptTitle } from '../helpers'
import { getSectionTitle } from '../Sections/helpers'
import styles from './ProtocolSummary.module.css'

export default function ProtocolSummary({ model }) {
    const { selected, sectionId, questions, setPage, selectSection } = model
    const attempt = selected.data
    const title = getAttemptTitle(attempt)
    const section = attempt.sections.find(row => row.section_id === sectionId)
    const scope = section ? getSectionTitle(section) : 'Все разделы'
    const all = !section
    const pages = getResultPages()
    const back = () => setPage(pages.sections)
    const reset = () => selectSection(null)
    const total = questions.data.total
    const hasQuestions = total > 0

    return (
        <section className={styles.protocol} aria-label="Протокол ответов">
            <h2>{title}</h2>
            <h3>{scope}</h3>
            <span>Вопросов в протоколе — {total}</span>
            <span hidden={hasQuestions}>
                Для перенесённой попытки вопросы не сохранились.
            </span>
            <div className={styles.actions}>
                <Button onClick={back}>К результатам разделов</Button>
                <Button hidden={all} onClick={reset}>Все разделы</Button>
            </div>
        </section>
    )
}
