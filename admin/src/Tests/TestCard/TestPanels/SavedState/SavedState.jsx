import React from "react"
import { formatTestPublication } from '../../../helpers'
import { getSavedMessages } from '../../../summary'
import { formatVersionDate } from '../../Publications/helpers'
import Metric from '../../TestStructure/Summary/Metric'
import styles from './SavedState.module.css'

export default function SavedState({ saved, latest }) {
    if (latest) {
        const published = formatVersionDate(latest.published_at)
        const author = latest.published_by_login
        const state = saved.has_unpublished_changes
            ? 'Есть неопубликованные изменения'
            : 'Соответствует публикации'
        const count = saved.changed_questions_count
        const archived = saved.has_archived_questions ? 'Есть' : 'Нет'

        return (
            <dl className={styles.summary} aria-label="Сведения о публикации">
                <Metric label="Последняя версия" value={latest.version} />
                <Metric label="Дата публикации" value={published} />
                <Metric label="Автор" value={author} />
                <Metric label="Сохранённый конструктор" value={state} />
                <Metric label="Изменившихся вопросов" value={count} />
                <Metric label="Архивные вопросы" value={archived} />
            </dl>
        )
    }

    const publication = formatTestPublication(saved)
    const messages = getSavedMessages(saved)
    const text = messages.join(' ')
    const hideMessages = !text

    return (
        <section className={styles.state} aria-label="Сведения о публикации">
            <dl>
                <dt>Последняя публикация</dt>
                <dd>{publication}</dd>
            </dl>
            <p hidden={hideMessages}>{text}</p>
        </section>
    )
}
