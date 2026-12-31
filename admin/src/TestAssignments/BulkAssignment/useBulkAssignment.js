import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useCardSnapshot, useRestoredCard } from '../../App/useCardSession.js'
import { useCardError } from '../../RecordCard/useCardError.js'
import { selectPublication } from '../AssignmentCard/publications.js'
import { toggleRecipient } from '../RecipientPicker/helpers.js'
import { validDateInputs } from '../validation.js'
import { bulkRequest, readPreview, writeBulk } from './bulkApi.js'
import {
    assignLabel,
    bulkConfirmation,
    findBulkField,
    getPreviewBody,
    newBulkAssignment
} from './helpers.js'

export function useBulkAssignment(props) {
    const { onDirty, onBusy, onSaved, onUnauthorized } = props
    const { onOpenRelated } = props
    const entity = 'test-assignments'
    const restored = useRestoredCard(entity)
    const [original] = useState(() => {
        const defaults = newBulkAssignment()
        return { ...defaults, ...props.initialAssignment }
    })
    const [state, render] = useState(() => ({
        draft: restored?.draft, pending: restored?.pending
    }))
    const [page, setPage] = useState(restored?.page ?? 'general')
    const [prompt, setPrompt] = useState(null)
    const [busy, setBusy] = useState(false)
    const lifetime = useRef(null)
    const latest = useRef(state)
    const { draft, pending, preview, result } = state
    const card = draft ?? original
    const dirty = Boolean(draft || pending)
    const validation = useCardError(setPage, onUnauthorized, findBulkField)
    const { form, error, errorId, reportError, clearError } = validation
    useCardSnapshot({ entity, bulk: true, page, draft, pending })

    useEffect(() => {
        onDirty?.(dirty)
    }, [dirty, onDirty])

    useLayoutEffect(() => {
        const controller = new AbortController()
        lifetime.current = { signal: controller.signal, running: false }
        return () => controller.abort()
    }, [])

    // Старые обработчики, в том числе из диалога подтверждения, не могут
    // отправить запрос после изменения состава или завершения операции.
    function setState(next) {
        latest.current = next
        render(next)
    }

    function available() {
        const { running, signal } = lifetime.current
        return !running && !signal.aborted && latest.current === state && !result
    }

    function change(fields) {
        if (!available() || pending) {
            return
        }
        clearError()
        setPrompt(null)
        setState({ draft: { ...card, ...fields } })
    }

    function update(field, value) {
        change({ [field]: value })
    }

    function exclude(row) {
        const option = {
            id: row.collaborator_id, label: row.collaborator_fullname
        }
        const selected = toggleRecipient(card.excluded_collaborator_ids, option)
        update('excluded_collaborator_ids', selected)
    }

    async function run(operation) {
        if (!available()) {
            return
        }
        const current = lifetime.current
        current.running = true
        setBusy(true)
        onBusy?.(true)
        clearError()
        try {
            const next = await operation(current.signal)
            if (current.signal.aborted) {
                return
            }
            setState(next)
            if (next.preview) {
                setPage('preview')
            }
            if (next.result) {
                onSaved?.()
            }
        } catch (problem) {
            if (current.signal.aborted) {
                return
            }
            // После неопределённого исхода записи разрешён только точный
            // повтор. Явный отказ сервера возвращает к новому расчёту.
            const rejected = [400, 404, 409, 413].includes(problem.status)
            if (!latest.current.pending || rejected) {
                setState({ draft })
            }
            reportError(problem)
        } finally {
            current.running = false
            if (!current.signal.aborted) {
                setBusy(false)
                onBusy?.(false)
            }
        }
    }

    function chooseVersion(row, info) {
        if (pending) {
            return
        }
        if (!row) {
            change({ test_version_id: null, version: null })
            return
        }
        return run(async signal => {
            const latest = info.published_version
            const fields = await selectPublication(row, latest, signal)
            return { draft: { ...card, ...fields } }
        })
    }

    function checkDates() {
        if (validDateInputs(form.current, reportError)) {
            return true
        }
        setState({ draft })
        return false
    }

    function calculate() {
        if (!available() || pending || !checkDates()) {
            return
        }
        return run(async signal => {
            const body = getPreviewBody(card)
            const preview = await readPreview({ body }, signal)
            return { draft, preview }
        })
    }

    function showPage(decision, offset) {
        if (!preview) {
            return
        }
        return run(async signal => {
            const body = preview.body
            const params = { body, previous: preview, decision, offset }
            const next = await readPreview(params, signal)
            return { draft, preview: next }
        })
    }

    function submit() {
        return run(async signal => {
            const request = pending ?? bulkRequest(preview)
            setState({ draft, pending: request })
            const result = await writeBulk(request, signal)
            return { result }
        })
    }

    function confirm(event) {
        if (!available() || !preview?.counts.recipients || prompt ||
            !checkDates()) {
            return
        }
        const origin = event.currentTarget
        const message = bulkConfirmation(card, preview.counts)
        const confirm = assignLabel(preview.counts.recipients)
        let answered = false
        function answer(accepted) {
            if (answered) {
                return
            }
            answered = true
            setPrompt(null)
            if (accepted) {
                return submit()
            }
        }
        setPrompt({
            title: 'Подтвердите назначение', message, confirm, origin, answer
        })
    }

    const retry = pending ? submit : undefined
    return {
        page, setPage, card, change, update, chooseVersion, onUnauthorized,
        preview, calculate, showPage, exclude, confirm, prompt, pending, retry,
        result, form, error, errorId, busy, onOpenRelated
    }
}
