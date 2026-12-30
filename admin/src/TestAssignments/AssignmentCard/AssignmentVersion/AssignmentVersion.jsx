import React from "react"
import RelationPicker from '../../../EntityLookup/RelationPicker'
import { getVersionPageInfo } from '../../../Tests/publication'
import {
    getPublicationColumns,
    previousWarning,
    publicationText
} from '../publications'
import styles from './AssignmentVersion.module.css'

export default function AssignmentVersion({ card, model }) {
    const path = 'tests/' + card.test_id + '/versions'
    const disabled = !card.test_id
    const columns = getPublicationColumns()
    const lookup = {
        searchable: false, skipSelected: true, reselect: true,
        getPageInfo: getVersionPageInfo, field: 'test_version_id',
        onUnauthorized: model.onUnauthorized
    }
    const name = publicationText(card)
    const warning = previousWarning(card)
    const message = warning && <p role="status">{warning}</p>

    return (
        <div className={styles.version}>
            <RelationPicker objectName="опубликованную версию"
                label="Опубликованная версия" path={path}
                columns={columns} lookup={lookup} disabled={disabled}
                name={name} id={card.test_version_id}
                onChange={model.chooseVersion} />
            {message}
        </div>
    )
}
