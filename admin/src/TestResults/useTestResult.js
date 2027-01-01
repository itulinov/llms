import {
    useEffect,
    useEffectEvent,
    useLayoutEffect,
    useRef,
    useState
} from 'react'
import { useCardSnapshot, useRestoredCard } from '../App/useCardSession.js'
import { useCardError } from '../RecordCard/useCardError.js'
import {
    getInvalidationRequest,
    getResultPages,
    positiveInt64
} from './helpers.js'
import { readResult, writeInvalidation } from './resultApi.js'
import { useResultDetails } from './useResultDetails.js'

function findReason(form, field) {
    return field === 'reason' ? form.querySelector('[data-field="reason"]') : null
}

function initialState(initialId, restored) {
    if (!restored || initialId && restored.saved.id !== initialId) {
        return {}
    }
    const { saved, pending, conflict, command } = restored
    return { saved, pending, conflict, command }
}

function getPageByTarget(target, pages) {
    if (target?.item_id) {
        return pages.protocol
    }

    if (target?.section_id) {
        return pages.sections
    }

    return target?.attempt_id ? pages.attempts : pages.general
}

export function useTestResult(props) {
    const { initialId, onBusy, onDirty, onSaved, onUnauthorized } = props
    const entity = 'test-results'
    const restored = useRestoredCard(entity)
    const pages = getResultPages()
    const [state, setView] = useState(() => initialState(initialId, restored))
    const initial = props.initialResult
    const direct = initialId && initial?.result_id === initialId
    const target = direct ? initial : null
    const initialPage = getPageByTarget(target, pages)
    const [page, setPage] = useState(restored?.page ?? initialPage)
    const [running, setRunning] = useState(null)
    const busy = Boolean(running)
    const latest = useRef(state)
    const lifetime = useRef(null)
    const { saved, command, conflict, pending } = state
    const dirty = Boolean(command || pending)
    // Во время первого POST диалог остаётся открытым до ответа сервера.
    const editing = Boolean(command && !pending && !conflict)
    const confirming = running?.confirming ?? editing
    const interrupted = dirty && !confirming
    const activePage = interrupted ? null : page
    const options = { onUnauthorized, target }
    const details = useResultDetails(saved, activePage, options)
    const validation = useCardError(setPage, onUnauthorized, findReason)
    const { form, error, errorId, clearError, reportError } = validation
    useCardSnapshot({ entity, saved, page, command, conflict, pending })

    useEffect(() => {
        onDirty?.(dirty)
    }, [dirty, onDirty])

    const trigger = useRef(null)
    const previousDirty = useRef(dirty)
    useLayoutEffect(() => {
        const finished = previousDirty.current && !dirty
        previousDirty.current = dirty
        if (finished && form.current) {
            // После аннулирования исходной кнопки больше нет.
            const dialog = form.current.closest('dialog')
            const tab = dialog?.querySelector('nav [aria-current="page"]')
            const target = trigger.current ?? tab
            target?.focus({ preventScroll: true })
        }
    }, [dirty, form])

    // Между нажатием и следующим рендером уже нельзя выдать второй ключ.
    function update(next) {
        latest.current = next
        setView(next)
    }

    function onPending(request) {
        update({ ...latest.current, pending: request })
    }

    async function run(operation, notify = false, expected = state) {
        const current = lifetime.current
        const { signal } = current
        if (current.running || signal.aborted || latest.current !== expected) {
            return false
        }
        current.running = true
        current.notify = notify
        const refreshing = Boolean(saved && !notify)
        setRunning({ confirming, refreshing })
        if (notify) {
            onBusy?.(true)
        }
        clearError()
        try {
            const record = await operation(signal)
            if (signal.aborted) {
                return false
            }
            update({ saved: record })
            return true
        } catch (problem) {
            if (!signal.aborted) {
                if (problem.status === 409 && !latest.current.pending) {
                    update({ ...latest.current, conflict: problem.code ?? true })
                }
                reportError(problem)
            }
            return false
        } finally {
            current.running = false
            if (!signal.aborted) {
                setRunning(null)
                if (notify) {
                    onBusy?.(false)
                    // Подтверждённая запись уже меняет оба справочника,
                    // даже если чтение обновлённой карточки оборвалось.
                    const next = latest.current
                    const accepted = next.pending?.confirmation
                    const changed = accepted || next.saved !== saved
                    if (!pending?.confirmation && changed) {
                        onSaved?.()
                    }
                }
            }
        }
    }

    const open = useEffectEvent(signal => {
        const previous = lifetime.current
        lifetime.current = { id: initialId, signal, running: false }
        const changed = previous && previous.id !== initialId
        if (changed) {
            if (previous.running && previous.notify) {
                onBusy?.(false)
            }
            update({})
            setPage(initialPage)
            clearError()
            setRunning(null)
        }
        if (initialId && (changed || !saved)) {
            const load = signal => readResult(initialId, signal)
            run(load, false, latest.current)
        }
    })

    useLayoutEffect(() => {
        const controller = new AbortController()
        open(controller.signal)
        return () => controller.abort()
    }, [initialId])

    function reload() {
        const id = saved?.id ?? initialId
        if (!id || pending) {
            return false
        }
        const revision = positiveInt64(saved?.revision) ?? 1n
        const changed = conflict === 'test_assignment_revision_conflict'
        const minimum = changed ? revision + 1n : revision
        const notify = Boolean(saved)
        return run(signal => readResult(id, signal, minimum), notify)
    }

    function openRelated(entity, id, origin) {
        function refresh(parentChanged) {
            if (!parentChanged || dirty) {
                return
            }
            const minimum = positiveInt64(saved.revision)
            return run(signal => readResult(saved.id, signal, minimum))
        }
        props.onOpenRelated(entity, id, origin, refresh)
    }

    function setReason(reason) {
        if (!saved || saved.invalidated_at || pending || conflict ||
            lifetime.current.running ||
            latest.current !== state) {
            return
        }
        const command = reason === null ? null : { reason }
        update({ ...state, command })
        clearError()
    }

    function invalidate() {
        if (!saved || saved.invalidated_at || pending || conflict) {
            return false
        }
        return run(signal => {
            const request = getInvalidationRequest(saved, command?.reason)
            return writeInvalidation({ saved, request, onPending }, signal)
        }, true)
    }

    function retry() {
        if (!pending) {
            return false
        }
        const params = { saved, request: pending, onPending }
        return run(signal => writeInvalidation(params, signal), true)
    }

    return {
        saved, page, setPage, busy, dirty, form, error, errorId, reload,
        openRelated, refreshing: running?.refreshing,
        command, setReason, conflict, pending, invalidate, retry,
        confirming, interrupted, trigger, ...details
    }
}
