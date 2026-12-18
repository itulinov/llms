import { useInfiniteList } from '../useInfiniteList'
import { useState, useEffect, useId } from 'react'
const empty = {
    code: '',
    login: '',
    lastname: '',
    firstname: '',
    middlename: '',
    email: '',
    sex: '',
    birth_date: '',
    hire_date: '',
    dismiss_date: '',
    is_dismiss: false
}
function workRelations(record) {
    const { position_id, position_name, subdivision_id, subdivision_name, org_id, org_name } = record
    return { position_id, position_name, subdivision_id, subdivision_name, org_id, org_name }
}

async function api(path, method = 'GET', body) {
    const c = new AbortController(),
        t = setTimeout(() => c.abort(), 10000)
    try {
        const r = await fetch('/api/admin/collaborators' + path, {
            method,
            signal: c.signal,
            headers: body ? { 'Content-Type': 'application/json' } : {},
            body: body ? JSON.stringify(body) : undefined
        })
        if (!r.ok) {
            const details =
                r.status === 409 ? await r.json().catch(() => null) : null
            const e = new Error(
                {
                    400: 'Проверьте поля.',
                    401: 'Сессия завершена.',
                    403: 'Доступ запрещён.',
                    404: 'Сотрудник не найден.',
                    409: 'Конфликт: данные изменены или действие запрещено.'
                }[r.status] || 'Сервис недоступен. Повторите запрос.'
            )
            e.status = r.status
            e.code = details?.error
            throw e
        }
        return r.json()
    } finally {
        clearTimeout(t)
    }
}
export function useEmployees(props) {
    const formId = 'employee-details-' + useId()
    const {
        onUnauthorized,
        embedded = false,
        initialId = null,
        onDirty = () => {},
        onSaved = () => {},
        onBusy = () => {}
    } = props

    const [q, setQ] = useState(''),
        [status, setStatus] = useState('all'),
        [card, setCard] = useState(null),
        [dirty, setDirty] = useState(false),
        [error, setError] = useState(''),
        [busy, setBusy] = useState(false),
        [conflict, setConflict] = useState(false),
        [version, setVersion] = useState(0)
    const [loginError, setLoginError] = useState('')
    const [login, setLogin] = useState(''),
        [password, setPassword] = useState(''),
        [confirm, setConfirm] = useState('')
    useEffect(() => {
        onDirty(dirty || Boolean(password) || Boolean(confirm) || Boolean(login))
    }, [dirty, password, confirm, login])
    useEffect(() => {
        onBusy(busy)
    }, [busy])
    useEffect(() => {
        if (embedded) open(initialId)
    }, [])
    const report = (e) => {
        setError(e.message)
        if (e.status === 401 || e.status === 403) onUnauthorized()
        if (e.status === 409) setConflict(true)
    }
    const list = useInfiniteList(
        embedded ? null : 'collaborators?' + new URLSearchParams({ q, status }),
        { revision: version, delay: q ? 300 : 0, onUnauthorized }
    )
    useEffect(() => {
        const fn = (e) => {
            if (dirty || password || confirm || login) {
                e.preventDefault()
                e.returnValue = ''
            }
        }
        window.addEventListener('beforeunload', fn)
        return () => window.removeEventListener('beforeunload', fn)
    }, [dirty, password, confirm, login])
    function mayLeave() {
        return !dirty || window.confirm('Отменить несохранённые изменения?')
    }
    async function open(id) {
        if (!mayLeave()) return
        setBusy(true)
        setError('')
        try {
            const d = id ? await api('/' + id) : { ...empty }
            setCard({
                ...d,
                _originalDismiss: d.is_dismiss,
                _originalLogin: d.login
            })
            setDirty(false)
            setConflict(false)
            setLoginError('')
            setLogin('')
            setPassword('')
            setConfirm('')
        } catch (e) {
            report(e)
        } finally {
            setBusy(false)
        }
    }
    function mainChanged(record, previous) {
        setCard(current => {
            if (current?.id !== card.id) return current
            // Сохраняем исходную версию черновика при конкурентном изменении.
            const version = current.updated_at === previous
                ? { updated_at: record.updated_at, updated_by: record.updated_by }
                : {}
            return { ...current, ...workRelations(record), ...version }
        })
    }

    async function refreshRelations() {
        setBusy(true)
        try {
            const saved = await api('/' + card.id)
            setCard(current => {
                if (current?.id !== saved.id) return current
                if (dirty) return { ...current, ...workRelations(saved) }
                return {
                    ...saved,
                    _originalDismiss: saved.is_dismiss,
                    _originalLogin: saved.login
                }
            })
        } catch (e) {
            report(e)
        } finally {
            setBusy(false)
        }
    }

    function openRelated(entity, id, origin) {
        props.onOpenRelated(entity, id, origin, refreshRelations)
    }

    function update(name, value) {
        setCard((current) => ({ ...current, [name]: value }))
        setDirty(true)
        if (name === 'login') {
            setLoginError('')
        }
    }

    async function save(e) {
        e?.preventDefault()
        if (busy) return false
        if (
            card.id &&
            card.is_dismiss === false &&
            card._originalDismiss &&
            !window.confirm(
                'При возвращении сотрудника в штат его доступ к LMS будет автоматически восстановлен. Продолжить?'
            )
        )
            return false
        setBusy(true)
        setError('')
        setLoginError('')
        try {
            const body = Object.fromEntries(
                Object.keys(empty).map((k) => [k, card[k] ?? ''])
            )
            if (body.sex && body.sex !== 'male' && body.sex !== 'female') {
                delete body.sex
            }
            if (card.id) {
                body.updated_at = card.updated_at
                if (body.login === (card._originalLogin ?? '')) {
                    delete body.login
                }
            }
            const d = await api(
                card.id ? '/' + card.id : '',
                card.id ? 'PUT' : 'POST',
                body
            )
            const saved = await api('/' + d.id)
            setCard({
                ...saved,
                _originalDismiss: saved.is_dismiss,
                _originalLogin: saved.login
            })
            setDirty(false)
            setConflict(false)
            setVersion((v) => v + 1)
            onSaved()
            return true
        } catch (e) {
            if (e.code === 'employee_login_taken') {
                setLoginError('Этот кадровый логин уже используется.')
                setConflict(false)
            } else {
                report(e)
            }
            return false
        } finally {
            setBusy(false)
        }
    }
    async function access(action) {
        if (action !== 'status' && (password !== confirm || !password)) {
            setError('Пароли должны совпадать.')
            return
        }
        setBusy(true)
        setError('')
        try {
            const suffix =
                action === 'create'
                    ? ''
                    : action === 'status'
                      ? '/status'
                      : '/password'
            await api(
                '/' + card.id + '/account' + suffix,
                action === 'status' ? 'PUT' : 'POST',
                action === 'status'
                    ? { is_active: !card.account.is_active }
                    : action === 'create'
                      ? { login, password }
                      : { password }
            )
            const saved = await api('/' + card.id)
            setCard({
                ...saved,
                _originalDismiss: saved.is_dismiss,
                _originalLogin: saved.login
            })
            setVersion((v) => v + 1)
            setLogin('')
            onSaved()
        } catch (e) {
            report(e)
        } finally {
            setPassword('')
            setConfirm('')
            setBusy(false)
        }
    }

    return {
        formId,
        card,
        error,
        busy,
        q,
        setQ,
        status,
        setStatus,
        open,
        list,
        setVersion,
        mayLeave,
        mainChanged,
        openRelated: props.onOpenRelated && openRelated,
        setCard,
        setDirty,
        save,
        conflict,
        loginError,
        update,
        login,
        setLogin,
        password,
        setPassword,
        confirm,
        setConfirm,
        dirty,
        access
    }
}
