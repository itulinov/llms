import { useLayoutEffect, useRef, useState } from 'react'
import { closePreview } from '../../publication.js'
import {
    getAssignmentRequest,
    getAttempt,
    getOtherDeadlines,
    getPreviewActions,
    getTimerOrigin,
    getTransition,
    isSameAttempt,
    readPreview,
    savesOnMove,
    submitPreview
} from '../../preview.js'
import {
    getAnswerByType,
    getDraftByType,
    hasDraftChanges
} from './Question/helpers.js'
import { useTimer } from './Timing/useTimer.js'

export function usePreview(session) {
    const { path, signal, start, done, fail } = session
    const dialog = useRef(null)
    const pending = useRef(false)
    const confirmed = useRef(null)
    const [response, setResponse] = useState(null)
    const [draft, setDraft] = useState(null)
    const [activeRequest, setActiveRequest] = useState(null)
    const [error, setError] = useState('')
    const [retry, setRetry] = useState(false)
    const [prompt, setPrompt] = useState(null)
    const state = response?.state
    const result = response?.result
    const assignment = response?.assignment
    const creditedResult = response?.credited_result
    const attemptNumber = assignment?.attempt_number ?? 1
    const attemptKey = response && response.preview_id + '/' + attemptNumber
    const item = state?.question.item_id
    const actions = getPreviewActions()
    const final = assignment?.is_final
    const hasResult = Boolean(result)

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
    }, [attemptKey, item, hasResult, final])

    function accept(data) {
        confirmed.current = data
        setResponse(data)
    }

    async function request(operation, options = {}) {
        const { fatal, reading, restart } = options
        // Обработчик старой кнопки может сработать до следующего рендера.
        if (pending.current || signal.aborted || confirmed.current !== response ||
            retry && !reading && !fatal) {
            return
        }
        pending.current = true
        setActiveRequest(options)
        setError('')
        setPrompt(null)
        try {
            if (restart) {
                await release()
            }
            let sentAt = performance.now()
            // У повторного чтения свой server_time. Не вычитаем из остатка
            // ещё раз время ожидания потерянного ответа.
            function onRead() {
                sentAt = performance.now()
            }
            const data = await operation(onRead)
            signal.throwIfAborted()
            if (!data) {
                done()
                return
            }
            setRetry(false)
            // Версию мог изменить таймер другого вопроса. Если попытку
            // не приняли, оставляем ввод до явной повторной отправки.
            const current = data.state
            const same = isSameAttempt(response, data)
            const sameItem = same && state && item === current?.question.item_id
            const unchanged = sameItem &&
                state.attempts_used === current.attempts_used &&
                state.answer_locked === current.answer_locked &&
                state.time_expired === current.time_expired
            if (unchanged && (!reading || retry)) {
                setError('Действие не выполнено. Проверьте ответ и повторите.')
            }
            if (same && result && (!reading || retry) && data.result &&
                data.state_version === response.state_version &&
                assignment?.can_start_next === data.assignment?.can_start_next) {
                setError('Действие не выполнено. Если нужно, повторите его.')
            }
            if (!unchanged) {
                const answer = current ? getDraftByType(current) : null
                setDraft(answer)
            }
            const now = performance.now()
            const timerOrigin = getTimerOrigin(response, data, sentAt, now)
            const otherDeadlines = getOtherDeadlines(response, data)
            accept({ ...data, timerOrigin, otherDeadlines })
        } catch (problem) {
            if (signal.aborted) {
                return
            }
            if (fatal || problem.status === 401 || problem.status === 403) {
                fail(problem)
                return
            }
            if (problem.status === 410) {
                accept(null)
                setDraft(null)
                setRetry(false)
                setError('Предпросмотр истёк. Начните прохождение заново.')
                return
            }
            if (problem.status === 400 || problem.status === 413) {
                setRetry(Boolean(reading))
                setError(problem.message)
                return
            }
            setRetry(true)
            setError('Не удалось получить состояние. Проверьте соединение.')
        } finally {
            pending.current = false
            if (!signal.aborted) {
                setActiveRequest(null)
            }
        }
    }

    function confirm(options, execute) {
        const origin = document.activeElement
        function answer(accepted) {
            setPrompt(null)
            if (accepted) {
                return execute()
            }
        }
        setPrompt({ ...options, origin, answer })
    }

    function change(answer) {
        setError('')
        setDraft(answer)
    }

    function submit(body) {
        const send = onRead => submitPreview(session, response, body, onRead)
        return request(send)
    }

    function attempt() {
        try {
            const answer = getAnswerByType(state.question, draft)
            const body = getAttempt(response, answer)
            return submit(body)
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
            const execute = () => submit(next.body)
            if (next.prompt) {
                confirm(next.prompt, execute)
                return
            }
            return execute()
        } catch (problem) {
            setError(problem.message)
        }
    }

    function refresh() {
        return request(() => readPreview(session, response), { reading: true })
    }

    function submitAssignment(action) {
        if (!assignment || !result || final) {
            return
        }
        try {
            const body = getAssignmentRequest(response, action)
            if (action === actions.finalize) {
                confirm({
                    title: 'Завершить назначение?',
                    message: 'Оставшиеся попытки станут недоступны.',
                    confirm: 'Завершить назначение'
                }, () => submit(body))
                return
            }
            return submit(body)
        } catch (problem) {
            setError(problem.message)
        }
    }

    const nextAttempt = () => submitAssignment(actions.nextAttempt)
    const advanceWait = () => submitAssignment(actions.advanceWait)
    const finalize = () => submitAssignment(actions.finalize)

    async function release() {
        if (response) {
            await closePreview(response, path, signal)
        }
    }

    function begin() {
        const launch = () => request(start, { fatal: true, restart: true })
        if (assignment && !final) {
            confirm({
                title: 'Запустить заново?',
                message: 'Текущее назначение и его результаты будут потеряны.',
                confirm: 'Запустить заново'
            }, launch)
            return
        }
        return launch()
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

    const busy = activeRequest !== null
    const disabled = busy || retry
    // Окончание интервала не отменяет подтверждение завершения или
    // перезапуска. После отмены диалога заново сверяем истёкший срок.
    const confirming = Boolean(prompt && assignment?.next_attempt_at)
    const remaining = useTimer(response, refresh, disabled || confirming)
    // При фоновой сверке версии можно продолжать ввод до своего срока.
    const editorDisabled = retry || (busy && !activeRequest.reading)
    return {
        dialog, response, state, result, draft, prompt, busy, disabled, retry,
        assignment, creditedResult, remaining, attemptKey,
        nextAttempt, advanceWait, finalize,
        editorDisabled, error, begin, change, attempt, move, refresh, dismiss
    }
}
