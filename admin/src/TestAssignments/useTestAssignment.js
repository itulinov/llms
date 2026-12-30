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
    changeAssignment,
    getAssignmentActions,
    getAssignmentState,
    getAvailableActions,
    newAssignment
} from './helpers.js'
import {
    getAssignmentRequest,
    readAssignment,
    writeAssignment
} from './assignmentApi.js'

function initialState(id, restored) {
    if (id) {
        return {}
    }
    if (restored) {
        const { saved, draft, pending, conflict } = restored
        const state = getAssignmentState(saved, draft)
        return { ...state, pending, conflict }
    }
    const record = newAssignment()
    return getAssignmentState(record)
}

function findField(form, field) {
    const name = field === 'expected_published_version'
        ? 'test_version_id'
        : field
    const controls = form.querySelectorAll('[data-field], [name]')
    for (const control of controls) {
        if (control.name === name || control.dataset.field === name) {
            return control
        }
    }
    return null
}

export function useTestAssignment(props) {
    const { initialId, onBusy, onDirty, onSaved, onUnauthorized } = props
    const entity = 'test-assignments'
    const restored = useRestoredCard(entity)
    const [state, setView] = useState(() => initialState(initialId, restored))
    const [page, setPage] = useState(restored?.page ?? 'general')
    const [busy, setBusy] = useState(false)
    const [notice, setNotice] = useState('')
    const lifetime = useRef(null)
    const latest = useRef(state)
    const { saved, original, draft, pending, conflict } = state
    const card = draft ?? original
    const dirty = Boolean(draft || pending)
    const allowed = getAvailableActions(saved)
    const actions = getAssignmentActions()
    const validation = useCardError(setPage, onUnauthorized, findField)
    const { reportError, clearError, form, error, errorId } = validation
    useCardSnapshot({ entity, saved, draft, page, pending, conflict })

    // Между окончанием запроса и рендером старый обработчик ещё доступен.
    // Он не должен отправить ту же операцию повторно с другим ключом.
    function setState(next) {
        latest.current = next
        setView(next)
    }

    useEffect(() => {
        onDirty?.(dirty)
    }, [dirty, onDirty])

    const loadFailed = useEffectEvent(reportError)
    const reset = useEffectEvent(() => {
        if (lifetime.current.running) {
            onBusy?.(false)
        }
        const next = initialState(initialId)
        setState(next)
        setPage('general')
        setBusy(false)
        setNotice('')
        clearError()
    })

    useLayoutEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        if (lifetime.current && lifetime.current.id !== initialId) {
            reset()
        }
        lifetime.current = { id: initialId, signal, running: false }

        async function load() {
            try {
                const record = await readAssignment(initialId, signal)
                if (!signal.aborted) {
                    const next = getAssignmentState(record)
                    setState(next)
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

    function change(fields) {
        const current = latest.current
        const locked = current.pending || lifetime.current.running
        if (locked || saved !== current.saved) {
            return
        }
        const next = changeAssignment(current, fields)
        setState(next)
        clearError()
        setNotice('')
    }

    function update(name, value) {
        change({ [name]: value })
    }

    function onPending(request) {
        setState({ ...latest.current, pending: request })
    }

    async function run(operation) {
        const current = lifetime.current
        if (!saved || current.running || current.signal.aborted ||
            latest.current !== state) {
            return false
        }
        current.running = true
        setBusy(true)
        onBusy?.(true)
        clearError()
        setNotice('')
        try {
            const result = await operation(current.signal)
            if (current.signal.aborted) {
                return false
            }
            const { record, confirmation } = result
            const next = getAssignmentState(record)
            setState(next)
            onSaved?.()
            if (!confirmation) {
                setNotice('Загружена актуальная карточка')
                return false
            }
            const newer = record.revision > confirmation.revision
            const message = newer
                ? 'Операция выполнена. Загружена более поздняя редакция.'
                : 'Назначение сохранено'
            setNotice(message)
            return true
        } catch (problem) {
            if (!current.signal.aborted) {
                if (problem.code === 'test_assignment_revision_conflict') {
                    setState({ ...latest.current, conflict: true })
                }
                reportError(problem)
            }
            return false
        } finally {
            current.running = false
            if (!current.signal.aborted) {
                setBusy(false)
                onBusy?.(false)
            }
        }
    }

    function reload() {
        if (!saved?.id || pending) {
            return false
        }
        return run(async signal => {
            const minimum = saved.revision + (conflict ? 1 : 0)
            const record = await readAssignment(saved.id, signal, minimum)
            return { record }
        })
    }

    function submit(action, input) {
        return run(signal => {
            const request = getAssignmentRequest(action, state, input)
            return writeAssignment({ saved, request, onPending }, signal)
        })
    }

    function save(event) {
        event?.preventDefault()
        const action = saved?.id ? actions.update : actions.create
        return submit(action)
    }

    function retry() {
        if (!pending) {
            return false
        }
        const params = { saved, request: pending, onPending }
        return run(signal => writeAssignment(params, signal))
    }

    const extend = due_at => submit(actions.extend, { due_at })
    const cancel = reason => submit(actions.cancel, { reason })
    const reassign = input => submit(actions.reassign, input)
    return {
        saved, card, draft, page, setPage, dirty, busy, allowed,
        change, update, save, extend, cancel, reassign,
        pending, retry, conflict, reload, form, error, errorId, notice
    }
}
