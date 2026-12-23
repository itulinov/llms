import React from "react"
import { formatTestPublication } from '../../../helpers'
import { getSavedMessages } from '../../../summary'
import styles from './SavedState.module.css'

export default function SavedState({ saved }) {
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
