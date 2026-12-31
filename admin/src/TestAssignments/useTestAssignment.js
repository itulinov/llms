import {
    useEffect,
    useEffectEvent,
    useLayoutEffect,
    useRef,
    useState
} from 'react'
import { useCardSnapshot, useRestoredCard } from '../App/useCardSession.js'
import { useCardError } from '../RecordCard/useCardError.js'
import { validDateInputs } from './validation.js'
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
import { isTestUUID } from '../Tests/testResponse.js'
import {
    latestPublication,
    previousWarning,
    selectPublication
} from './AssignmentCard/publications.js'

function initialState(id, restored, initialAssignment) {
    if (id) {
        return {}
    }
    if (restored) {
        const { saved, draft, pending, conflict, command } = restored
        const state = getAssignmentState(saved, draft)
        return { ...state, pending, conflict, command }
    }
    const record = newAssignment(initialAssignment)
    return getAssignmentState(record)
}

function findField(form, field) {
    const name = field === 'expected_published_version'
        ? 'test_version_id'
        : field
    const scope = form.querySelector?.('dialog[open]') ?? form
    const controls = scope.querySelectorAll('[data-field], [name]')
    for (const control of controls) {
        if (control.name === name || control.dataset.field === name) {
            return control
        }
    }
    return null
}

function editFields(state, fields) {
    const { command } = state
    if (!command) {
        return changeAssignment(state, fields)
    }
    const input = { ...command.input, ...fields }
    return { ...state, command: { ...command, input } }
}

export function useTestAssignment(props) {
    const { initialId, onBusy, onDirty, onSaved, onUnauthorized } = props
    const entity = 'test-assignments'
    const restored = useRestoredCard(entity)
    const [state, setView] = useState(() => {
        return initialState(initialId, restored, props.initialAssignment)
    })
    const [page, setPage] = useState(restored?.page ?? 'general')
    const [busy, setBusy] = useState(false)
    const [notice, setNotice] = useState('')
    const [prompt, setPrompt] = useState(null)
    const lifetime = useRef(null)
    const latest = useRef(state)
    const { saved, original, draft, pending, conflict, command } = state
    const origin = useRef(null)
    const [relatedId, setRelatedId] = useState(null)
    const card = draft ?? original
    const dirty = Boolean(draft || pending || command)
    const allowed = getAvailableActions(saved)
    const actions = getAssignmentActions()
    const validation = useCardError(setPage, onUnauthorized, findField)
    const { reportError, clearError, form, error, errorId } = validation
    useCardSnapshot({ entity, saved, draft, page, pending, conflict, command })

    // Между окончанием запроса и рендером старый обработчик ещё доступен.
    // Он не должен отправить ту же операцию повторно с другим ключом.
    function setState(next) {
        latest.current = next
        setView(next)
    }

    useEffect(() => {
        onDirty?.(dirty)
    }, [dirty, onDirty])

    // После отмены и повторной выдачи исходной кнопки больше нет.
    useLayoutEffect(() => {
        if (command || !origin.current) {
            return
        }
        const trigger = origin.current
        origin.current = null
        if (!trigger.isConnected && document.activeElement === document.body) {
            const dialog = form.current?.closest('dialog')
            const current = dialog?.querySelector('nav [aria-current="page"]')
            current?.focus({ preventScroll: true })
        }
    }, [command, form, saved])

    const loadFailed = useEffectEvent(reportError)
    const reset = useEffectEvent(() => {
        if (lifetime.current.running) {
            onBusy?.(false)
        }
        const next = initialState(initialId, null, props.initialAssignment)
        setState(next)
        setPage('general')
        setPrompt(null)
        setBusy(false)
        setRelatedId(null)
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
        if (command && conflict) {
            return
        }
        const current = latest.current
        const locked = current.pending || lifetime.current.running
        if (locked || saved !== current.saved) {
            return
        }
        const next = editFields(current, fields)
        setState(next)
        clearError()
        setRelatedId(null)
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
        setRelatedId(null)
        setNotice('')
        try {
            const result = await operation(current.signal)
            if (current.signal.aborted) {
                return false
            }
            if (result.edit) {
                setState(result.edit)
                setNotice(result.notice ?? '')
                return false
            }
            const { record, confirmation } = result
            if (record.id !== saved.id) {
                setPage('general')
            }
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
                if (isTestUUID(problem.details?.id)) {
                    setRelatedId(problem.details.id)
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

    function refreshRelated() {
        if (!saved?.id || pending) {
            return
        }
        return run(async signal => {
            const record = await readAssignment(saved.id, signal, saved.revision)
            if (draft && record.revision !== saved.revision) {
                const notice = 'Назначение изменилось. Ваши правки сохранены ' +
                    'в черновике.'
                return { edit: { ...state, conflict: true }, notice }
            }
            const edit = getAssignmentState(record, draft)
            return { edit }
        })
    }

    function openRelated(entity, id, trigger) {
        props.onOpenRelated(entity, id, trigger, refreshRelated)
    }

    function submit(action, input) {
        if (pending) {
            return false
        }
        return run(signal => {
            const request = getAssignmentRequest(action, state, input)
            return writeAssignment({ saved, request, onPending }, signal)
        })
    }

    function ask(title, message, confirm, trigger) {
        return new Promise(resolve => {
            function answer(accepted) {
                setPrompt(null)
                resolve(accepted)
            }
            setPrompt({ title, message, confirm, origin: trigger, answer })
        })
    }

    async function save(event) {
        event?.preventDefault()
        if (pending) {
            return retry()
        }
        const action = saved?.id ? actions.update : actions.create
        const warning = allowed.create && previousWarning(card)
        if (warning) {
            const title = 'Назначить предыдущую версию?'
            const submitter = event?.nativeEvent?.submitter
            const trigger = submitter ?? document.activeElement
            const message = warning + '\n' + card.test_name
            const accepted = await ask(title, message, 'Назначить', trigger)
            if (!accepted) {
                return false
            }
        }
        return submit(action)
    }

    async function requestReload(event) {
        if (dirty) {
            const title = 'Загрузить актуальную карточку?'
            const message = 'Несохранённые изменения будут потеряны.'
            const trigger = event.currentTarget
            const accepted = await ask(title, message, 'Загрузить', trigger)
            if (!accepted) {
                return
            }
        }
        return reload()
    }

    function retry() {
        if (!pending) {
            return false
        }
        const params = { saved, request: pending, onPending }
        return run(signal => writeAssignment(params, signal))
    }

    function chooseVersion(row, info) {
        if (!row) {
            change({ version: null, test_version_id: null })
            return
        }
        return run(async signal => {
            const latest = info.published_version
            const fields = await selectPublication(row, latest, signal)
            const edit = editFields(state, fields)
            return { edit }
        })
    }

    function begin(action, trigger) {
        if (!allowed[action] || pending || lifetime.current.running) {
            return
        }
        origin.current = trigger
        clearError()
        setNotice('')
        if (action === actions.reassign) {
            return run(async signal => {
                const input = await latestPublication(saved.test_id, signal)
                const edit = { ...state, command: { action, input } }
                return { edit }
            })
        }
        const input = action === actions.extend
            ? { due_at: original.due_at }
            : { reason: '' }
        setState({ ...state, command: { action, input } })
    }

    function answer(accepted) {
        if (!command || pending || lifetime.current.running) {
            return
        }
        if (accepted && conflict) {
            return reload()
        }
        if (accepted) {
            const dialog = form.current?.querySelector('dialog[open]')
            if (!validDateInputs(dialog, reportError)) {
                return false
            }
            return submit(command.action, command.input)
        }
        clearError()
        setState({ ...state, command: null })
    }

    // До определённого ответа храним ввод вместе с запросом. После обрыва
    // показываем только повтор, при отказе снова открываем исходную форму.
    const visibleCommand = pending && !busy ? null : command
    return {
        saved, card, draft, page, setPage, dirty, busy, allowed,
        change, update, save, openRelated,
        prompt, command: visibleCommand, origin, begin, answer, chooseVersion,
        relatedId,
        onUnauthorized, requestReload,
        pending, retry, conflict, reload, form, error, errorId, notice
    }
}
