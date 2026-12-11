import React from 'react'
import Button from '../../Button'
import Input from '../../Input'
import styles from './EmployeeForm.module.css'

export default function EmployeeForm({ model }) {
    const { save, card, setCard, setDirty, busy } = model
    return (
        <form className={styles.root} onSubmit={save}>
            {Object.entries({
                code: 'Код',
                lastname: 'Фамилия',
                firstname: 'Имя',
                middlename: 'Отчество',
                email: 'Email',
                hire_date: 'Дата приёма',
                dismiss_date: 'Дата увольнения'
            }).map(([k, label]) => (
                <label className={styles.label} key={k}>
                    {label}
                    <Input
                        required={k === 'lastname'}
                        type={
                            k.endsWith('_date')
                                ? 'date'
                                : k === 'email'
                                  ? 'email'
                                  : 'text'
                        }
                        value={card[k] ?? ''}
                        onChange={(e) => {
                            setCard({ ...card, [k]: e.target.value })
                            setDirty(true)
                        }}
                    />
                </label>
            ))}
            <label className={styles.label}>
                <Input
                    type="checkbox"
                    checked={card.is_dismiss}
                    onChange={(e) => {
                        setCard({ ...card, is_dismiss: e.target.checked })
                        setDirty(true)
                    }}
                />
                Уволен
            </label>
            <p>
                {card.position_name || 'Должность не назначена'} ·{' '}
                {card.subdivision_name} · {card.org_name}
            </p>
            <Button disabled={busy}>Сохранить</Button>
        </form>
    )
}
