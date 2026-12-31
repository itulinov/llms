import React from "react"
import Button from '../../../Button'
import {
    default as FilterSelect
} from '../../../TestAssignments/AssignmentFilters/FilterSelect'
import { getResultPages } from '../../helpers'
import { getAttemptTitle } from '../helpers'
import { getSectionLabels } from './helpers'
import Pagination from './Pagination'
import Question from './Question'
import styles from './Protocol.module.css'

export default function Protocol({ model }) {
    const { selected, questions, setPage, selectSection, showQuestions } = model
    const attempt = selected.data
    const title = getAttemptTitle(attempt)
    const pages = getResultPages()
    const back = () => setPage(pages.sections)
    const labels = getSectionLabels(attempt)
    const change = (_, id) => selectSection(id || null)
    const items = questions.data?.items ?? []
    const noSections = !attempt.sections.length
    const complete = !attempt.legacy
    const notice = questions.data?.total === 0
        ? 'Для перенесённой попытки вопросы не сохранились.'
        : 'Попытка перенесена. Подробные данные могут быть неполными.'

    return (
        <section className={styles.protocol} aria-label="Протокол ответов">
            <h2>{title}</h2>
            <div className={styles.actions}>
                <div hidden={noSections}>
                    <FilterSelect card={model} name="sectionId" label="Раздел"
                        labels={labels} update={change} />
                </div>
                <Button onClick={back}>К результатам разделов</Button>
            </div>
            <span hidden={complete}>{notice}</span>
            <Pagination request={questions} show={showQuestions}
                label="Вопросов в протоколе" />
            {items.map(row => (
                <Question key={row.item_id} row={row} model={model}
                    labels={labels} />
            ))}
        </section>
    )
}
