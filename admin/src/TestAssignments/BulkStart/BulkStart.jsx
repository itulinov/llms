import React from "react"
import CardHeader from '../../RecordCard/CardHeader'
import AssignmentTest from '../AssignmentTest'
import { publicationText } from '../AssignmentCard/publications'
import styles from './BulkStart.module.css'

export default function BulkStart({ onClose, onUnauthorized }) {
    const [card, change] = React.useState({})
    const publication = publicationText(card)

    return (
        <section className={styles.start}>
            <CardHeader title="Массовое назначение" onClose={onClose} />
            <div className={styles.selection}>
                <AssignmentTest card={card} change={change}
                    onUnauthorized={onUnauthorized} />
                <p role="status">{publication}</p>
                <p>Выбор получателей и выдача группе пока недоступны.</p>
            </div>
        </section>
    )
}
