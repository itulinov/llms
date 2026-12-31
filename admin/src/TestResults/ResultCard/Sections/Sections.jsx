import React from "react"
import Button from '../../../Button'
import { getResultPages } from '../../helpers'
import { getAttemptTitle } from '../helpers'
import { getSectionRule } from './helpers'
import Section from './Section'
import styles from './Sections.module.css'

export default function Sections({ model }) {
    const { selected, sectionId, selectSection, setPage } = model
    const attempt = selected.data
    const title = getAttemptTitle(attempt)
    const rule = getSectionRule(attempt)
    const pages = getResultPages()
    const attempts = () => setPage(pages.attempts)
    function protocol(id) {
        selectSection(id)
        setPage(pages.protocol)
    }
    const all = () => protocol(null)

    return (
        <section className={styles.sections} aria-label="Результаты разделов">
            <h2>{title}</h2>
            <p>{rule}</p>
            <div className={styles.actions}>
                <Button onClick={attempts}>Сменить попытку</Button>
                <Button onClick={all}>К протоколу попытки</Button>
            </div>
            {attempt.sections.map(row => (
                <Section key={row.section_id} row={row}
                    sectionId={sectionId} onOpen={protocol} />
            ))}
        </section>
    )
}
