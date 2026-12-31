import React from "react"
import RelationField from '../../../RecordCard/RelationField'
import styles from './RecordFields.module.css'

export default function RecordFields({ fields, onOpen }) {
    return (
        <dl className={styles.fields}>
            {fields.map(([label, value, entity, id]) => (
                <RelationField key={label} label={label} value={value}
                    entity={entity} id={id} onOpen={onOpen} />
            ))}
        </dl>
    )
}
