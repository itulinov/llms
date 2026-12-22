import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { structureApi } from '../structure-api'
import { getTypeChange } from './conversion'
import {
    checkQuestionResponse,
    getQuestionBody,
    getQuestionDraft,
    isQuestionChanged,
    newQuestion
} from './helpers'

function useDirtyGuard(dirty, onDirty) {
    useEffect(() => {
        onDirty(dirty)
    }, [dirty, onDirty])

    useEffect(() => {
        if (!dirty) {
            return
        }
        function protect(event) {
            event.preventDefault()
            event.returnValue = ''
        }
        window.addEventListener('beforeunload', protect)
        return () => window.removeEventListener('beforeunload', protect)
    }, [dirty])
}

export function useQuestion(props) {
    const { initialId, onDirty, onBusy, onSaved, onUnauthorized } = props
    const [saved, setSaved] = useState(() => initialId ? null : newQuestion())
    const [draft, setDraft] = useState(null)
    const [typeChange, setTypeChange] = useState(null)
    const [page, setPage] = useState('general')
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [notice, setNotice] = useState('')
    const lifetime = useRef(null)
    const saving = useRef(false)
    const original = useMemo(() => saved && getQuestionDraft(saved), [saved])
    const card = draft ?? original
    const dirty = Boolean(draft)
    useDirtyGuard(dirty, onDirty)

    function reportError(problem) {
        if (problem.status === 401 || problem.status === 403) {
            onUnauthorized?.()
        }
        const unavailable = 'Не удалось связаться с сервером.'
        const timeout = problem.name === 'AbortError'
        const offline = problem instanceof TypeError || timeout
        setError(offline ? unavailable : problem.message)
    }

    const loadFailed = useEffectEvent(reportError)
    useEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        lifetime.current = signal

        async function load() {
            try {
                const path = 'questions/' + initialId
                const record = await structureApi(path, 'GET', undefined, signal)
                if (!signal.aborted) {
                    checkQuestionResponse(record, initialId)
                    setSaved(record)
                }
            } catch (problem) {
                if (!signal.aborted) {
                    loadFailed(problem)
                }
            }
        }

        if (initialId) {
            load()
        }
        return () => controller.abort()
    }, [initialId])

    function applyDraft(next) {
        const changed = isQuestionChanged(original, next)
        setDraft(changed ? next : null)
        setError('')
        setNotice('')
    }

    function update(name, value) {
        if (name === 'type') {
            const change = getTypeChange(card, value)
            if (change.loss) {
                setTypeChange(change)
                return
            }
            applyDraft(change.card)
            return
        }
        applyDraft({ ...card, [name]: value })
    }

    function confirmTypeChange() {
        applyDraft(typeChange.card)
        setTypeChange(null)
    }

    function cancelTypeChange() {
        setTypeChange(null)
    }

    function updateData(changes) {
        update('data', { ...card.data, ...changes })
    }

    function showInvalidField() {
        if (page !== 'general') {
            flushSync(() => setPage('general'))
        }
    }

    async function save(event) {
        event?.preventDefault()
        const signal = lifetime.current
        if (!saved || typeChange || saving.current || signal.aborted) {
            return false
        }
        saving.current = true
        setBusy(true)
        onBusy(true)
        setError('')
        setNotice('')
        try {
            const path = saved.id ? 'questions/' + saved.id : 'questions'
            const method = saved.id ? 'PUT' : 'POST'
            const body = getQuestionBody(card, saved)
            const record = await structureApi(path, method, body, signal)
            if (signal.aborted) {
                return false
            }
            checkQuestionResponse(record, saved.id)
            setSaved(record)
            setDraft(null)
            setNotice('Вопрос сохранён')
            onSaved()
            return true
        } catch (problem) {
            if (!signal.aborted) {
                if (problem instanceof RangeError) {
                    setPage('general')
                }
                reportError(problem)
            }
            return false
        } finally {
            if (!signal.aborted) {
                saving.current = false
                setBusy(false)
                onBusy(false)
            }
        }
    }

    return {
        saved, card, update, updateData, save, busy, dirty, error, notice,
        page, setPage, showInvalidField,
        typeChange, confirmTypeChange, cancelTypeChange
    }
}
