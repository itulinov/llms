import React, { useId, useLayoutEffect, useRef, useState } from 'react'
import Button from '../Button'
import CardField from './CardField'
import { structureApi } from '../structure-api'
import styles from './PasswordActions.module.css'

export const loginRequired = 'Для установки пароля укажите и сохраните логин.'
const messages = {
    employee_changed: 'Карточка изменена. Откройте её заново.',
    account_changed: 'Карточка изменена. Откройте её заново.',
    portal_login_required: loginRequired
}

export function validatePassword(password, confirm) {
    const length = [...password].length
    if (length < 12 || length > 128) {
        return { field: 'password', message: 'Пароль должен содержать от 12 до 128 символов.' }
    }
    if (password !== confirm) return { field: 'confirm', message: 'Пароли должны совпадать.' }
    return null
}

export default function PasswordActions({ path, name, version, disabled, onChanged, onUnauthorized, onOpen }) {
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
        if (onOpen() === false) return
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
            {editing && <PasswordDialog path={path} name={name} version={version} onUnauthorized={onUnauthorized}
                onChanged={onChanged} onClose={() => setEditing(false)} />}
        </>
    )
}

function PasswordField({ name, label, fields, update, problem }) {
    const hintId = useId()
    const invalid = problem?.field === name

    return (
        <div className={styles.field}>
            <CardField card={fields} update={update} name={name} label={label} type="password"
                required wide externalErrorId={invalid ? hintId : undefined} />
            {invalid && (
                <>
                    <button className={styles.indicator} type="button" aria-label={'Ошибка в поле «' + label + '»'}
                        aria-describedby={hintId} onClick={event => event.currentTarget.focus()}>
                        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                            <path d="M2 2L10 10M10 2L2 10" stroke="currentColor" strokeWidth="1.6" />
                        </svg>
                    </button>
                    <span id={hintId} role="tooltip" className={styles.hint}>{problem.message}</span>
                </>
            )}
        </div>
    )
}

function PasswordDialog({ path, name, version, onChanged, onUnauthorized, onClose }) {
    const dialog = useRef(null)
    const titleId = useId()
    const [fields, setFields] = useState({ password: '', confirm: '' })
    const [validated, setValidated] = useState(false)
    const [error, setError] = useState('')
    const [busy, setBusy] = useState(false)

    const problem = validated ? validatePassword(fields.password, fields.confirm) : null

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
        setValidated(true)
        if (validatePassword(fields.password, fields.confirm)) return
        setBusy(true)
        setError('')
        try {
            const result = await structureApi(path + '/password', 'PUT', {
                password: fields.password, updated_at: version
            })
            onChanged(result)
            onClose()
        } catch (e) {
            if (e.status === 401 || e.status === 403) onUnauthorized?.()
            setError(messages[e.code] || e.message)
            setBusy(false)
        }
    }

    return (
        <dialog ref={dialog} className={styles.dialog} aria-labelledby={titleId} onCancel={cancel}>
            <header>
                <strong id={titleId}>Изменить пароль — {name}</strong>
                <Button type="button" aria-label="Закрыть окно смены пароля" disabled={busy} onClick={cancel}>×</Button>
            </header>
            <form noValidate onSubmit={submit}>
                <fieldset disabled={busy}>
                    <PasswordField name="password" label="Новый пароль" fields={fields} update={update} problem={problem} />
                    <PasswordField name="confirm" label="Подтверждение пароля" fields={fields} update={update} problem={problem} />
                    {error && <div role="alert">{error}</div>}
                    <footer>
                        <Button type="submit">Сохранить</Button>
                    </footer>
                </fieldset>
            </form>
        </dialog>
    )
}
