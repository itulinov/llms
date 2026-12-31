import React from "react"
import RelationPicker from '../../../EntityLookup/RelationPicker'
import FilterVersion from '../FilterVersion'
import styles from './FilterRelations.module.css'

export default function FilterRelations({ card, change, onUnauthorized }) {
    const lookup = { skipSelected: true, onUnauthorized }
    const employees = [['ФИО', row => row.fullname], ['Логин', row => row.login]]
    const tests = [['Тест', row => row.name], ['Код', row => row.code]]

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

    return (
        <div className={styles.relations}>
            <RelationPicker label="Сотрудник" objectName="сотрудника"
                path="collaborators" lookup={lookup} columns={employees}
                id={card.collaborator_id} name={card.collaborator_fullname}
                onChange={chooseEmployee} />
            <RelationPicker label="Тест" objectName="тест"
                path="tests" lookup={lookup} columns={tests}
                id={card.test_id} name={card.test_name} onChange={chooseTest} />
            <FilterVersion card={card} change={change}
                onUnauthorized={onUnauthorized} />
        </div>
    )
}
