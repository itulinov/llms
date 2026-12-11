import React from 'react'
import EmployeeField from './EmployeeField'
import SexField from './SexField'
import EmploymentFields from './EmploymentFields'
import WorkRelations from './WorkRelations'
import styles from './EmployeeForm.module.css'

const nameFields = [
    { name: 'lastname', label: 'Фамилия', required: true },
    { name: 'firstname', label: 'Имя' },
    { name: 'middlename', label: 'Отчество' }
]

export default function EmployeeForm({ model }) {
    const { save, card, update, loginError } = model
    const fieldProps = { card, update }
    return (
        <form className={styles.root} id="employee-details" onSubmit={save}>
            <div className={styles.group}>
                {nameFields.map((field) => (
                    <EmployeeField key={field.name} {...fieldProps} {...field} />
                ))}
                <SexField value={card.sex} update={update} />
                <div className={styles.birthDate}>
                    <EmployeeField
                        {...fieldProps}
                        name="birth_date"
                        label="Дата рождения"
                        type="date"
                    />
                </div>
            </div>
            <div className={styles.group}>
                <EmployeeField
                    {...fieldProps}
                    name="login"
                    label="Кадровый логин"
                    error={loginError}
                />
                <EmployeeField
                    {...fieldProps}
                    name="email"
                    label="Email"
                    type="email"
                />
                <EmployeeField {...fieldProps} name="code" label="Код" />
            </div>
            <EmploymentFields {...fieldProps} />
            <WorkRelations card={card} />
        </form>
    )
}
