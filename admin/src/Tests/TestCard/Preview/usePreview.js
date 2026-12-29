import { useLayoutEffect, useRef, useState } from 'react'
import { closePreview } from '../../publication.js'
import { getTransition, readPreview, submitPreview } from '../../preview.js'
import { getAnswerByType, getDraftByType } from './Question/helpers.js'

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

    async function request(operation, fatal = false) {
        if (pending.current || signal.aborted) {
            return
        }
        pending.current = true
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
            // При неподтверждённом переходе оставляем ввод пользователя.
            if (state && data.state_version === response.state_version) {
                setError('Переход не выполнен. Проверьте ответ и повторите.')
            } else {
                const answer = data.state ? getDraftByType(data.state) : null
                setDraft(answer)
            }
            const receivedAt = performance.now()
            setResponse({ ...data, receivedAt })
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

    function move(position, skip = false) {
        try {
            const answer = skip ? null : getAnswerByType(state.question, draft)
            const next = getTransition(response, answer, position)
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
        return request(() => readPreview(session, response))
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
        }, true)
    }

    function dismiss(event) {
        event.preventDefault()
        event.stopPropagation()
        if (pending.current) {
            return
        }
        const close = () => request(release, true)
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
        error, begin, change, move, refresh, dismiss
    }
}
