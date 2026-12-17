import React from 'react'
import styles from '../../../RecordCard/Relations.module.css'

export default function WorkRelations({ card }) {
    const position = card.position_name || 'Должность не назначена'
    const subdivision = card.subdivision_name || '—'
    const organization = card.org_name || '—'

    return (
        <dl className={styles.root}>
            <div>
                <dt>Основная должность</dt>
                <dd>{position}</dd>
            </div>
            <div>
                <dt>Подразделение</dt>
                <dd>{subdivision}</dd>
            </div>
            <div>
                <dt>Организация</dt>
                <dd>{organization}</dd>
            </div>
        </dl>
    )
}
