import React from 'react'
import Input from '../../../Input'
import EmployeeField from '../EmployeeField'
import styles from './EmploymentFields.module.css'

export default function EmploymentFields({ card, update }) {
    function changeDismissal(event) {
        update('is_dismiss', event.target.checked)
    }

    return (
        <div className={styles.root}>
            <EmployeeField
                card={card}
                update={update}
                name="hire_date"
                label="Дата приёма"
                type="date"
            />
            <EmployeeField
                card={card}
                update={update}
                name="dismiss_date"
                label="Дата увольнения"
                type="date"
            />
            <label className={styles.dismissed}>
                <Input
                    className={styles.checkbox}
                    type="checkbox"
                    checked={card.is_dismiss}
                    onChange={changeDismissal}
                />
                Уволен
            </label>
        </div>
    )
}
