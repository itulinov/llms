import React from 'react'
import EmployeePicker from './EmployeePicker'
import CardMessage from '../../RecordCard/CardMessage'
import Button from '../../Button'
import Input from '../../Input'
import styles from './PositionAssignment.module.css'

export default function PositionAssignment({ model }) {
    const { editor, date, setDate, busy, dirty, assign } = model
    const collaboratorId = editor.value.collaborator_id
    const title = collaboratorId ? 'Сотрудник: ' + collaboratorId : 'Вакантна'
    const disabled = busy || dirty

    function changeDate(event) {
        setDate(event.target.value)
    }

    function unassign() {
        assign('unassign')
    }

    return (
        <section className={styles.root}>
            {dirty && <CardMessage status="Сохраните изменения в разделе «Общие сведения», чтобы изменить закрепление." />}
            <p>{title}</p>
            <label className={styles.label}>
                Кадровая дата
                <Input type="date" value={date} onChange={changeDate} />
            </label>
            {collaboratorId ? (
                <Button disabled={disabled} onClick={unassign}>
                    Открепить
                </Button>
            ) : (
                <EmployeePicker model={model} />
            )}
        </section>
    )
}
