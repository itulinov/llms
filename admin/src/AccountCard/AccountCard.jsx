import React, { useEffect, useEffectEvent, useId, useState } from 'react'
import PasswordActions, { validatePassword } from '../RecordCard/PasswordActions'
import CardMessage from '../RecordCard/CardMessage'
import Select from '../Select'
import RecordCard from '../RecordCard'
import CardField from '../RecordCard/CardField'
import RelationField from '../RecordCard/RelationField'
import RelationPicker from '../EntityLookup/RelationPicker'
import { structureApi } from '../structure-api'
import styles from './AccountCard.module.css'

const columns = [
    ['ФИО', item => item.fullname],
    ['Код', item => item.code],
    ['Должность', item => item.position_name],
    ['Подразделение', item => item.subdivision_name]
]
const emptyCredentials = { login: '', password: '', confirm: '' }
const conflicts = {
    last_active_admin: 'Нельзя заблокировать последнего активного администратора.',
    account_login_taken: 'Этот логин администратора уже используется.',
    employee_linked: 'Сотрудник уже привязан к другому администратору.',
    employee_dismissed: 'Сотрудник уволен. Нельзя привязать его или активировать связанного администратора.',
    account_changed: 'Карточка изменена. Откройте её заново.'
}

export default function AccountCard({ currentUserId, login, onClose, onOpenRelated, onUnauthorized,
    onDirty, onBusy, onSaved, closePrompt }) {
    const formId = useId()
    const [account, setAccount] = useState(login ? null : { is_active: true, collaborator_id: null })
    const [credentials, setCredentials] = useState(emptyCredentials)
    const creating = Boolean(account && !account.id)
    const [draft, setDraft] = useState(null)
    const [error, setError] = useState('')
    const [notice, setNotice] = useState('')
    const [busy, setBusy] = useState(false)
    const [revision, setRevision] = useState(0)
    const dirty = Boolean(draft) || Object.values(credentials).some(Boolean)
    const current = draft || account
    const checkSession = useEffectEvent(() => onUnauthorized?.())

    useEffect(() => {
        onDirty(dirty)
        if (!dirty) return
        function protect(event) {
            event.preventDefault()
            event.returnValue = ''
        }
        window.addEventListener('beforeunload', protect)
        return () => window.removeEventListener('beforeunload', protect)
    }, [dirty])

    const savedLogin = useEffectEvent(() => account?.login || login)
    useEffect(() => {
        const name = savedLogin()
        if (!name) return
        const controller = new AbortController()
        const { signal } = controller
        const query = new URLSearchParams({ login: name })
        structureApi('accounts/by-login?' + query, 'GET', undefined, signal)
            .then(result => {
                if (!signal.aborted) setAccount(result)
            })
            .catch(e => {
                if (signal.aborted) return
                if (e.status === 401 || e.status === 403) checkSession()
                setError(e.status === 404 ? 'Администратор не найден' : 'Не удалось загрузить карточку администратора.')
            })
        return () => controller.abort()
    }, [login, revision])

    function update(field, value) {
        setCredentials(previous => ({ ...previous, [field]: value }))
        setError('')
    }

    function passwordChanged({ updated_at }) {
        setAccount(previous => ({ ...previous, updated_at }))
        setError('')
        setNotice('Пароль успешно изменён')
        onSaved()
    }

    function changeAccount(changes) {
        setNotice('')
        const next = { ...current, ...changes }
        const unchanged = next.collaborator_id === account.collaborator_id && next.is_active === account.is_active
        setDraft(unchanged ? null : next)
        setError('')
    }

    function choose(item) {
        changeAccount({ collaborator_id: item?.id ?? null, fullname: item?.fullname })
    }

    async function save(event) {
        event?.preventDefault()
        if (busy) return false
        if (creating) {
            const { login, password, confirm } = credentials
            if (!/^[a-zA-Z0-9._@+-]{3,128}$/.test(login.trim())) {
                setError('Логин должен содержать от 3 до 128 символов. Допустимы латинские буквы, цифры и . _ @ + -')
                return false
            }
            const problem = validatePassword(password, confirm)
            if (problem) {
                setError(problem.message)
                return false
            }
        } else if (!dirty) return true
        setNotice('')
        setBusy(true)
        onBusy(true)
        setError('')
        try {
            const changes = { collaborator_id: current.collaborator_id, is_active: current.is_active }
            const saved = creating
                ? await structureApi('accounts', 'POST', {
                    login: credentials.login.trim(), password: credentials.password, ...changes
                })
                : await structureApi('accounts/' + account.id, 'PUT', {
                    ...changes, updated_at: account.updated_at
                })
            setCredentials(emptyCredentials)
            setAccount(saved)
            setDraft(null)
            onSaved()
            if (!creating && account.is_active && !saved.is_active) onUnauthorized?.()
            return true
        } catch (e) {
            if (e.status === 401 || e.status === 403) onUnauthorized?.()
            setError(conflicts[e.code] || e.message)
            return false
        } finally {
            setBusy(false)
            onBusy(false)
        }
    }

    function openEmployee(entity, id, origin) {
        onOpenRelated(entity, id, origin, async () => {
            if (!dirty) {
                setRevision(n => n + 1)
                return
            }
            try {
                const employee = await structureApi('collaborators/' + id)
                setDraft(previous => previous?.collaborator_id === id
                    ? { ...previous, fullname: employee.fullname } : previous)
            } catch (e) {
                setError(e.message)
            }
        })
    }

    return (
        <RecordCard record={account || {}} title={creating ? 'Новый администратор' : (account?.login || login) + ' — Администратор'}
            onClose={onClose} page="general" onChange={() => {}} busy={busy}
            extraActions={account?.id && currentUserId && account.id !== currentUserId && (
                <PasswordActions path={'accounts/' + account.id} name={account.login} version={account.updated_at}
                    disabled={busy} onChanged={passwordChanged}
                    onUnauthorized={onUnauthorized} onOpen={() => setNotice('')} />
            )}
            formId={account ? formId : undefined} dirty={dirty} save={save} closePrompt={closePrompt}>
            <CardMessage error={error} status={account ? notice : 'Загрузка…'} />
            {account && (
                <form id={formId} onSubmit={save} className={styles.form}>
                    {creating && (
                        <div className={styles.group}>
                            <CardField card={credentials} update={update} name="login" label="Логин" required />
                            <CardField card={credentials} update={update} name="password" label="Пароль"
                                type="password" required wide />
                            <CardField card={credentials} update={update} name="confirm" label="Подтверждение пароля"
                                type="password" required wide />
                        </div>
                    )}
                    <dl className={styles.fields}>
                        {!creating && <RelationField label="Логин" value={account.login} />}
                        <RelationField label="Роль" value="Администратор" />
                        <div>
                            <dt><label htmlFor={formId + '-status'}>Статус</label></dt>
                            <dd className={styles.status}>
                                <Select id={formId + '-status'} disabled={busy}
                                    value={current.is_active ? 'active' : 'blocked'}
                                    onChange={event => changeAccount({ is_active: event.target.value === 'active' })}>
                                    <option value="active">Активен</option>
                                    <option value="blocked">Заблокирован</option>
                                </Select>
                            </dd>
                        </div>
                    </dl>
                    <RelationPicker label="Сотрудник" objectName="сотрудника" entity="collaborators"
                        path={'collaborators?available_for=' + (account.id || 'new')} columns={columns}
                        isAvailable={item => !item.is_dismiss && (!item.account || item.account.id === account.id)}
                        id={current.collaborator_id} name={current.fullname}
                        onChange={choose} onOpen={openEmployee} />
                </form>
            )}
        </RecordCard>
    )
}
