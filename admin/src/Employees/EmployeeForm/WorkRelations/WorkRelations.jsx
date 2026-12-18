import React from 'react'
import RelationField from '../../../RecordCard/RelationField'
import styles from '../../../RecordCard/Relations.module.css'

export default function WorkRelations({ card, onOpen }) {
    return (
        <dl className={styles.singleLine}>
            <RelationField
                label="Основная должность" entity="positions"
                id={card.position_id} value={card.position_name}
                empty="Должность не назначена" onOpen={onOpen}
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
