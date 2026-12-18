import React from 'react'
import CardField from '../../RecordCard/CardField'
import RelationField from '../../RecordCard/RelationField'
import SexField from './SexField'
import EmploymentFields from './EmploymentFields'
import WorkPath from './WorkRelations/WorkPath'
import WorkRelations from './WorkRelations'
import styles from './EmployeeForm.module.css'

const nameFields = [
    { name: 'lastname', label: 'Фамилия', required: true, requiredHint: true },
    { name: 'firstname', label: 'Имя' },
    { name: 'middlename', label: 'Отчество' }
]

export default function EmployeeForm({ model, onShowPositions }) {
    const { save, card, update, loginError } = model
    const fieldProps = { card, update }
    return (
        <form className={styles.root} id={model.formId} onSubmit={save}>
            <div className={styles.group}>
                {nameFields.map((field) => (
                    <CardField key={field.name} {...fieldProps} {...field} />
                ))}
                <SexField value={card.sex} update={update} />
                <div className={styles.birthDate}>
                    <CardField
                        {...fieldProps}
                        name="birth_date"
                        label="Дата рождения"
                        type="date"
                    />
                </div>
            </div>
            <div className={styles.group}>
                <CardField
                    {...fieldProps}
                    name="login"
                    label="Логин"
                    required={!card.id}
                    requiredHint={!card.id}
                    error={loginError}
                />
                <CardField
                    {...fieldProps}
                    name="email"
                    label="Email"
                    type="email"
                />
                <CardField {...fieldProps} name="code" label="Код" />
                <dl className={styles.administrator}>
                    <RelationField
                        label="Администратор" entity="accounts" empty=""
                        id={card.account?.login} value={card.account?.login} onOpen={model.openRelated}
                    />
                </dl>
            </div>
            {!card.id && (
                <div className={styles.group}>
                    <CardField {...fieldProps} wide name="portal_password" type="password" label="Новый пароль портала" />
                    <CardField {...fieldProps} wide name="portal_confirm" type="password" label="Подтверждение пароля" />
                </div>
            )}
            <EmploymentFields {...fieldProps} />
            <WorkRelations card={card} onShowPositions={onShowPositions} onOpen={model.openRelated} />
            <WorkPath card={card} onOpen={model.openRelated} />
        </form>
    )
}
