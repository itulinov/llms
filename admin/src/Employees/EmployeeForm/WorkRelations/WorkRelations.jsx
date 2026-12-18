import React from 'react'
import arrowRight from './arrow_right.svg'
import RelationField from '../../../RecordCard/RelationField'
import styles from '../../../RecordCard/Relations.module.css'

export default function WorkRelations({ card, onOpen, onShowPositions }) {
    return (
        <dl className={styles.singleLine}>
            <RelationField
                label="Основная должность" entity="positions"
                id={card.position_id} value={card.position_name}
                empty="Должность не назначена" onOpen={onOpen}
                suffix={card.has_multiple_positions && (
                    <button type="button" className={styles.positions} onClick={onShowPositions}
                        title="Должности и история" aria-label="Должности и история">
                        <img src={arrowRight} width="6" height="12" alt="" />
                    </button>
                )}
            />
            <RelationField
                label="Подразделение" entity="subdivisions"
                id={card.subdivision_id} value={card.subdivision_name} onOpen={onOpen}
            />
            <RelationField
                label="Организация" entity="orgs"
                id={card.org_id} value={card.org_name} onOpen={onOpen}
            />
            <RelationField
                label="Администратор" entity="accounts" empty=""
                id={card.account?.login} value={card.account?.login} onOpen={onOpen}
            />
        </dl>
    )
}
