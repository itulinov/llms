import React, { useId, useLayoutEffect, useRef, useState } from 'react'
import Button from '../Button'
import CardField from '../RecordCard/CardField'
import { structureApi } from '../structure-api'
import styles from './PasswordActions.module.css'

export function validatePassword(password, confirm) {
    const length = [...password].length
    if (length < 12 || length > 128) return 'Пароль должен содержать от 12 до 128 символов.'
    if (password !== confirm) return 'Пароли должны совпадать.'
    return ''
}

export default function PasswordActions({ account, disabled, onChanged, onUnauthorized, onOpen }) {
    const trigger = useRef(null)
    const menuId = useId()
    const [editing, setEditing] = useState(false)

    function positionMenu(event) {
        const menu = event.currentTarget
        if (!menu.matches(':popover-open')) return
        const rect = trigger.current.getBoundingClientRect()
        menu.style.left = Math.max(0, Math.min(rect.left, innerWidth - menu.offsetWidth)) + 'px'
        menu.style.top = rect.bottom + 'px'
        menu.querySelector('button').focus()
    }

    function open(event) {
        event.currentTarget.parentElement.hidePopover()
        trigger.current.focus()
        onOpen()
        setEditing(true)
    }

    return (
        <>
            <Button type="button" ref={trigger} disabled={disabled} className={styles.trigger}
                aria-label="Дополнительные действия" title="Дополнительные действия"
                aria-haspopup="menu" popoverTarget={menuId}>…</Button>
            <div id={menuId} popover="auto" role="menu" onToggle={positionMenu} className={styles.menu}>
                <Button type="button" role="menuitem" onClick={open}>Изменить пароль</Button>
            </div>
            {editing && <PasswordDialog account={account} onUnauthorized={onUnauthorized}
                onChanged={onChanged} onClose={() => setEditing(false)} />}
        </>
    )
}

function PasswordDialog({ account, onChanged, onUnauthorized, onClose }) {
    const dialog = useRef(null)
    const titleId = useId()
    const [fields, setFields] = useState({ password: '', confirm: '' })
    const [error, setError] = useState('')
    const [busy, setBusy] = useState(false)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        node.querySelector('input').focus()
        return () => node.close()
    }, [])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        if (!busy) onClose()
    }

    function update(key, value) {
        setFields(previous => ({ ...previous, [key]: value }))
        setError('')
    }

    async function submit(event) {
        event.preventDefault()
        if (busy) return
        const problem = validatePassword(fields.password, fields.confirm)
        if (problem) {
            setError(problem)
            return
        }
        setBusy(true)
        setError('')
        try {
            const result = await structureApi('accounts/' + account.id + '/password', 'PUT', {
                password: fields.password, updated_at: account.updated_at
            })
            onChanged(result.updated_at)
            onClose()
        } catch (e) {
            if (e.status === 401 || e.status === 403) onUnauthorized?.()
            setError(e.code === 'account_changed' ? 'Карточка изменена. Откройте её заново.' : e.message)
            setBusy(false)
        }
    }

    return (
        <dialog ref={dialog} className={styles.dialog} aria-labelledby={titleId} onCancel={cancel}>
            <header>
                <strong id={titleId}>Изменить пароль — {account.login}</strong>
                <Button type="button" aria-label="Закрыть окно смены пароля" disabled={busy} onClick={cancel}>×</Button>
            </header>
            <form onSubmit={submit}>
                <fieldset disabled={busy}>
                    <CardField card={fields} update={update} name="password" label="Новый пароль" type="password" required wide />
                    <CardField card={fields} update={update} name="confirm" label="Подтверждение пароля" type="password" required wide />
                    {error && <div role="alert">{error}</div>}
                    <footer>
                        <Button type="button" onClick={cancel}>Отмена</Button>
                        <Button type="submit">Изменить пароль</Button>
                    </footer>
                </fieldset>
            </form>
        </dialog>
    )
}
