import React from "react"
import RecordFields from '../../../TestAssignments/AssignmentCard/RecordFields'
import {
    getAssignmentFields,
    getOutcomeFields,
    getRelatedFields
} from './helpers'
import styles from './General.module.css'

export default function General({ model, onOpen }) {
    const { saved } = model
    const employee = [
        ['ФИО', saved.collaborator_fullname],
        ['Должность', saved.position_name],
        ['Подразделение', saved.subdivision_name],
        ['Организация', saved.org_name]
    ]
    const assignment = getAssignmentFields(saved)
    const outcome = getOutcomeFields(saved)
    const related = getRelatedFields(saved)

    return (
        <section className={styles.general} aria-label="Общие сведения">
            <h2>Итог засчитанной попытки</h2>
            <RecordFields fields={outcome} />
            <h2>Сотрудник на момент первого запуска</h2>
            <RecordFields fields={employee} />
            <h2>Публикация и назначение</h2>
            <RecordFields fields={assignment} />
            <h2>Актуальные карточки</h2>
            <RecordFields fields={related} onOpen={onOpen} />
        </section>
    )
}
