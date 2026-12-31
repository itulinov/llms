import React from "react"
import Button from '../../../../Button'
import RecordFields from '../../../../TestAssignments/AssignmentCard/RecordFields'
import { getResultPages } from '../../../helpers'
import { getAttemptTitle } from '../../helpers'
import { getAttemptFields } from '../helpers'
import styles from './AttemptDetails.module.css'

export default function AttemptDetails({ row, model }) {
    if (!row) {
        return <p>Выберите попытку на этой странице для просмотра сведений.</p>
    }

    const pages = getResultPages()
    const fields = getAttemptFields(row)
    const title = getAttemptTitle(row)
    const complete = !row.legacy
    const sections = () => model.setPage(pages.sections)
    function protocol() {
        model.selectSection(null)
        model.setPage(pages.protocol)
    }

    return (
        <article className={styles.details} aria-label="Сведения о попытке">
            <h2>{title}</h2>
            <p hidden={complete}>
                Попытка перенесена из старой версии. Подробные данные
                могут быть неполными.
            </p>
            <RecordFields fields={fields} />
            <div className={styles.actions}>
                <Button onClick={sections}>К результатам разделов</Button>
                <Button onClick={protocol}>К протоколу попытки</Button>
            </div>
        </article>
    )
}
