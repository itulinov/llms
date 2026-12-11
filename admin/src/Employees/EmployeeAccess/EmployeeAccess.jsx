import React from 'react'
import Input from '../../Input'
import AccessControls from './AccessControls'
import styles from './EmployeeAccess.module.css'

export default function EmployeeAccess({ model }) {
    const { card, login, setLogin } = model
    const { account } = card
    const activeLabel = account?.is_active ? 'Активна' : 'Заблокирована'
    const canManageAccount = !account || account.role === 'employee'

    function changeLogin(event) {
        setLogin(event.target.value)
    }

    const identity = account ? (
        <p>
            {account.login} · {account.role} · {activeLabel}
        </p>
    ) : (
        <label className={styles.label}>
            Логин
            <Input autoComplete="off" value={login} onChange={changeLogin} />
        </label>
    )
    const controls = canManageAccount ? <AccessControls model={model} /> : null

    return (
        <section className={styles.root}>
            <h2 className={styles.heading}>Доступ в LMS</h2>
            {identity}
            {controls}
        </section>
    )
}
