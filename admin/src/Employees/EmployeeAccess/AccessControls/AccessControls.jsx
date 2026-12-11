import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import styles from './AccessControls.module.css'

export default function AccessControls({ model }) {
    const {
        card,
        password,
        setPassword,
        confirm,
        setConfirm,
        busy,
        dirty,
        access
    } = model
    const { account } = card
    const disabled = busy || dirty
    const cannotRestore = !account?.is_active && card.is_dismiss
    const statusDisabled = disabled || cannotRestore
    const passwordAction = account ? 'Установить пароль' : 'Создать доступ'
    const statusAction = account?.is_active ? 'Заблокировать' : 'Разблокировать'

    function changePassword(event) {
        setPassword(event.target.value)
    }
    function changeConfirmation(event) {
        setConfirm(event.target.value)
    }
    function savePassword() {
        access(account ? 'password' : 'create')
    }
    function toggleStatus() {
        access('status')
    }

    const statusButton = account ? (
        <Button disabled={statusDisabled} onClick={toggleStatus}>
            {statusAction}
        </Button>
    ) : null
    const notice = dirty ? <p>Сначала сохраните кадровые изменения.</p> : null

    return (
        <>
            <label className={styles.label}>
                Новый пароль
                <Input
                    type="password"
                    autoComplete="new-password"
                    value={password}
                    onChange={changePassword}
                />
            </label>
            <label className={styles.label}>
                Подтверждение пароля
                <Input
                    type="password"
                    autoComplete="new-password"
                    value={confirm}
                    onChange={changeConfirmation}
                />
            </label>
            <Button disabled={disabled} onClick={savePassword}>
                {passwordAction}
            </Button>
            {statusButton}
            {notice}
        </>
    )
}
