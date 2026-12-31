import React from "react"
import RelationPicker from '../../../EntityLookup/RelationPicker'
import AssignmentTest from '../../AssignmentTest'
import AssignmentPeriod from '../AssignmentPeriod'
import AssignmentVersion from '../AssignmentVersion'
import RecordFields from '../RecordFields'
import { getGeneralFields, getScheduleFields } from '../helpers'
import styles from './AssignmentGeneral.module.css'

export default function AssignmentGeneral({ model, onOpen }) {
    const { saved, card, allowed, update, change, onUnauthorized } = model
    const period = <AssignmentPeriod card={card} update={update} />
    if (saved.id) {
        const links = [
            ['Сотрудник', saved.collaborator_fullname,
                'collaborators', saved.collaborator_id],
            ['Тест', saved.test_name, 'tests', saved.test_id],
            ['Опубликованная версия', 'Версия ' + saved.version]
        ]
        const fields = getGeneralFields(saved)
        const dates = getScheduleFields(saved)
        const schedule = allowed.update ? period : <RecordFields fields={dates} />
        return (
            <div className={styles.general}>
                <RecordFields fields={links} onOpen={onOpen} />
                {schedule}
                <RecordFields fields={fields} onOpen={onOpen} />
            </div>
        )
    }
    const lookup = { skipSelected: true, onUnauthorized }
    const employee = { ...lookup, field: 'collaborator_id' }
    const columns = [['ФИО', row => row.fullname], ['Логин', row => row.login]]
    const select = row => change({
        collaborator_id: row?.id ?? null,
        collaborator_fullname: row?.fullname ?? ''
    })
    return (
        <div className={styles.general}>
            <RelationPicker label="Сотрудник" objectName="сотрудника"
                path="collaborators?status=active" lookup={employee}
                id={card.collaborator_id} name={card.collaborator_fullname}
                columns={columns} onChange={select} />
            <AssignmentTest card={card} change={change}
                onUnauthorized={onUnauthorized} />
            <AssignmentVersion card={card} model={model} />
            {period}
        </div>
    )
}
