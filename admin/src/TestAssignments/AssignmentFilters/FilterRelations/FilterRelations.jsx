import React from "react"
import RelationPicker from '../../../EntityLookup/RelationPicker'
import { getVersionPageInfo } from '../../../Tests/publication'
import { getPublicationColumns } from '../../AssignmentCard/publications'
import styles from './FilterRelations.module.css'

export default function FilterRelations({ card, change, onUnauthorized }) {
    const lookup = { skipSelected: true, onUnauthorized }
    const employees = [['ФИО', row => row.fullname], ['Логин', row => row.login]]
    const tests = [['Тест', row => row.name], ['Код', row => row.code]]
    const versions = getPublicationColumns()
    const path = 'tests/' + card.test_id + '/versions'
    const versionLookup = {
        ...lookup, searchable: false, getPageInfo: getVersionPageInfo
    }
    const disabled = !card.test_id
    const version = card.version ? 'Версия ' + card.version : ''

    function chooseEmployee(row) {
        change({
            collaborator_id: row?.id,
            collaborator_fullname: row?.fullname
        })
    }

    function chooseTest(row) {
        change({
            test_id: row?.id,
            test_name: row?.name,
            test_version_id: null,
            version: null
        })
    }

    function chooseVersion(row) {
        change({ test_version_id: row?.id, version: row?.version })
    }

    return (
        <div className={styles.relations}>
            <RelationPicker label="Сотрудник" objectName="сотрудника"
                path="collaborators" lookup={lookup} columns={employees}
                id={card.collaborator_id} name={card.collaborator_fullname}
                onChange={chooseEmployee} />
            <RelationPicker label="Тест" objectName="тест"
                path="tests" lookup={lookup} columns={tests}
                id={card.test_id} name={card.test_name} onChange={chooseTest} />
            <RelationPicker label="Опубликованная версия"
                objectName="опубликованную версию" disabled={disabled}
                path={path} lookup={versionLookup} columns={versions}
                id={card.test_version_id} name={version}
                onChange={chooseVersion} />
        </div>
    )
}
