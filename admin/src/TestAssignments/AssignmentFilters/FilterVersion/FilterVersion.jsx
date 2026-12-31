import React from "react"
import RelationPicker from '../../../EntityLookup/RelationPicker'
import { getVersionPageInfo } from '../../../Tests/publication'
import { getPublicationColumns } from '../../AssignmentCard/publications'
import styles from './FilterVersion.module.css'

export default function FilterVersion({ card, change, onUnauthorized }) {
    const columns = getPublicationColumns()
    const path = 'tests/' + card.test_id + '/versions'
    const lookup = {
        skipSelected: true, onUnauthorized, searchable: false,
        getPageInfo: getVersionPageInfo
    }
    const disabled = !card.test_id
    const version = card.version ? 'Версия ' + card.version : ''

    function choose(row) {
        change({ test_version_id: row?.id, version: row?.version })
    }

    return (
        <div className={styles.version}>
            <RelationPicker label="Опубликованная версия"
                objectName="опубликованную версию" disabled={disabled}
                path={path} lookup={lookup} columns={columns}
                id={card.test_version_id} name={version} onChange={choose} />
        </div>
    )
}
