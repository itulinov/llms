import { useLayoutEffect, useRef, useState } from 'react'
import { closePreview } from '../../publication.js'
import {
    getAttempt,
    getOtherDeadlines,
    getTimerOrigin,
    getTransition,
    readPreview,
    savesOnMove,
    submitPreview
} from '../../preview.js'
import {
    getAnswerByType,
    getDraftByType,
    hasDraftChanges
} from './Question/helpers.js'

export function usePreview(session) {
    const { path, signal, start, done, fail } = session
    const dialog = useRef(null)
    const pending = useRef(false)
    const [response, setResponse] = useState(null)
    const [draft, setDraft] = useState(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [retry, setRetry] = useState(false)
    const [prompt, setPrompt] = useState(null)
    const state = response?.state
    const result = response?.result
    const item = state?.question.item_id

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [])

    useLayoutEffect(() => {
        const node = dialog.current
        node.scrollTop = 0
        const title = node.querySelector('[tabindex="-1"]')
        title?.focus({ preventScroll: true })
    }, [item, result])

    async function request(operation, { fatal, reading = false } = {}) {
        if (pending.current || signal.aborted) {
            return
        }
        pending.current = true
        const sentAt = performance.now()
        setBusy(true)
        setError('')
        setPrompt(null)
        try {
            const data = await operation()
            signal.throwIfAborted()
            if (!data) {
                done()
                return
            }
            setRetry(false)
            // Версию мог изменить таймер другого вопроса. Если попытку
            // не приняли, оставляем ввод до явной повторной отправки.
            const current = data.state
            const unchanged = state && item === current?.question.item_id &&
                state.attempts_used === current.attempts_used &&
                state.answer_locked === current.answer_locked &&
                state.time_expired === current.time_expired
            if (unchanged && (!reading || retry)) {
                setError('Действие не выполнено. Проверьте ответ и повторите.')
            }
            if (!unchanged) {
                const answer = current ? getDraftByType(current) : null
                setDraft(answer)
            }
            const now = performance.now()
            const timerOrigin = getTimerOrigin(response, data, sentAt, now)
            const otherDeadlines = getOtherDeadlines(response, data)
            setResponse({ ...data, timerOrigin, otherDeadlines })
        } catch (problem) {
            if (signal.aborted) {
                return
            }
            if (fatal || problem.status === 401 || problem.status === 403) {
                fail(problem)
                return
            }
            if (problem.status === 410) {
                setResponse(null)
                setDraft(null)
                setRetry(false)
                setError('Предпросмотр истёк. Начните прохождение заново.')
                return
            }
            if (problem.status === 400 || problem.status === 413) {
                setRetry(reading)
                setError(problem.message)
                return
            }
            setRetry(true)
            setError('Не удалось получить состояние. Проверьте соединение.')
        } finally {
            pending.current = false
            if (!signal.aborted) {
                setBusy(false)
            }
        }
    }

    function confirm(options, execute) {
        const origin = document.activeElement
        function answer(accepted) {
            setPrompt(null)
            if (accepted) {
                execute()
            }
        }
        setPrompt({ ...options, origin, answer })
    }

    function change(answer) {
        setError('')
        setDraft(answer)
    }

    function attempt() {
        try {
            const answer = getAnswerByType(state.question, draft)
            const body = getAttempt(response, answer)
            return request(() => submitPreview(session, response, body))
        } catch (problem) {
            setError(problem.message)
        }
    }

    function move(position, skip = false) {
        try {
            const save = !skip && savesOnMove(state)
            const answer = save ? getAnswerByType(state.question, draft) : null
            const discard = !save && !state.answer_locked &&
                hasDraftChanges(state, draft)
            const next = getTransition(response, answer, position, discard)
            const submit = () => submitPreview(session, response, next.body)
            const execute = () => request(submit)
            if (next.prompt) {
                confirm(next.prompt, execute)
                return
            }
            execute()
        } catch (problem) {
            setError(problem.message)
        }
    }

    function refresh() {
        return request(() => readPreview(session, response), { reading: true })
    }

    async function release() {
        if (response) {
            await closePreview(response, path, signal)
        }
    }

    function begin() {
        return request(async () => {
            await release()
            return start()
        }, { fatal: true })
    }

    function dismiss(event) {
        event.preventDefault()
        event.stopPropagation()
        if (pending.current) {
            return
        }
        const close = () => request(release, { fatal: true })
        if (!state) {
            close()
            return
        }
        confirm({
            title: 'Закрыть предпросмотр?',
            message: 'Введённые ответы будут потеряны.',
            confirm: 'Закрыть'
        }, close)
    }

    const disabled = busy || retry
    return {
        dialog, response, state, result, draft, prompt, busy, disabled, retry,
        error, begin, change, attempt, move, refresh, dismiss
    }
}
