import { loginRequired, validatePassword } from '../RecordCard/PasswordActions'
import { useResultLinks } from '../TestResults/RelatedResults/useResultLinks'
import {
    useAssignmentLinks
} from '../TestAssignments/RelatedAssignments/useAssignmentLinks'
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
    const { position_id, position_name, has_multiple_positions, subdivision_id, subdivision_name, subdivision_path, org_id, org_name } = record
    return { position_id, position_name, has_multiple_positions, subdivision_id, subdivision_name, subdivision_path, org_id, org_name }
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
    const [notice, setNotice] = useState('')
    const [loginError, setLoginError] = useState('')
    const scope = { collaborator_id: card?.id }
    const assignments = useAssignmentLinks(props, scope)
    const results = useResultLinks(props, scope)
    const dismissed = card?.is_dismiss || card?._originalDismiss
    const canAssign = Boolean(card?.id && !dismissed && props.onOpenRelated)

    useEffect(() => {
        onDirty(dirty)
    }, [dirty])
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
            if (dirty) {
                e.preventDefault()
                e.returnValue = ''
            }
        }
        window.addEventListener('beforeunload', fn)
        return () => window.removeEventListener('beforeunload', fn)
    }, [dirty])
    function mayLeave() {
        return !dirty || window.confirm('Отменить несохранённые изменения?')
    }
    async function open(id) {
        if (!mayLeave()) return
        setNotice('')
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
                if (dirty) return { ...current, ...workRelations(saved), account: saved.account }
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

    function openRelated(entity, id, origin, refreshSection) {
        props.onOpenRelated(entity, id, origin, () => Promise.all([refreshRelations(), refreshSection?.()]))
    }

    function assignTest(event) {
        if (!canAssign || busy) {
            return
        }
        const initialAssignment = {
            collaborator_id: card.id,
            collaborator_fullname: card.fullname
        }
        assignments.open(null, event.currentTarget, { initialAssignment })
    }

    function openPassword() {
        setNotice('')
        if (!card._originalLogin?.trim()) {
            setError(loginRequired)
            return false
        }
        setError('')
        return true
    }

    function passwordChanged({ updated_at, updated_by }) {
        setCard(current => ({ ...current, updated_at, updated_by }))
        setNotice('Пароль успешно изменён')
        setVersion(v => v + 1)
        onSaved()
    }

    function update(name, value) {
        setNotice('')
        if (name === 'login' && error === loginRequired) setError('')
        setCard((current) => ({ ...current, [name]: value }))
        setDirty(true)
        if (name === 'login') {
            setLoginError('')
        }
    }

    async function save(e) {
        e?.preventDefault()
        if (busy) return false
        setNotice('')
        const password = card.id ? '' : card.portal_password || ''
        if (!card.id && (password || card.portal_confirm)) {
            const problem = validatePassword(password, card.portal_confirm || '')
            if (problem || !card.login?.trim()) {
                setError(problem?.message || 'Для установки пароля портала укажите логин.')
                return false
            }
        }
        if (
            card.id &&
            card.is_dismiss === false &&
            card._originalDismiss &&
            !window.confirm(
                'При возвращении в штат будут сняты блокировки сотрудника и связанного администратора, вызванные увольнением. Продолжить?'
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
            if (password) body.portal_password = password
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
            if (e.code === 'last_active_admin') {
                setError('Увольнение заблокирует последнего активного администратора. Сначала назначьте другого администратора.')
                setConflict(false)
            } else if (e.code === 'employee_login_taken') {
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
    return {
        formId,
        assignments, canAssign, assignTest, results,
        version,
        canChangePassword: Boolean(card?.id && props.currentUserId && card.account?.id !== props.currentUserId),
        openPassword,
        passwordChanged,
        notice,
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
        dirty
    }
}
