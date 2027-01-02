import { useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import { downloadExport, readExport, requiresPersonalData } from '../exportApi.js'
import { getExportChoices, getExportErrorByStatus } from './helpers.js'

export function useExportDialog(dialog) {
    const ref = useRef(null)
    const origin = dialog?.origin
    const opened = Boolean(dialog)
    useLayoutEffect(() => {
        if (!opened) {
            return
        }
        const node = ref.current
        node.showModal()
        return () => {
            node.close()
            requestAnimationFrame(() => {
                const lost = document.activeElement === document.body
                if (origin?.isConnected && lost) {
                    origin.focus({ preventScroll: true })
                }
            })
        }
    }, [opened, origin])
    return ref
}

export function useAnalyticsExport(main, details, onUnauthorized) {
    const [dialog, setDialog] = useState(null)
    const unauthorized = useEffectEvent(onUnauthorized)
    const applied = main.query
    const detail = details.query
    const available = main.data && !main.busy &&
        (!detail || details.data && !details.busy)
    const current = available && dialog && dialog.applied === applied &&
        dialog.detail === detail
    if (dialog && !current) {
        setDialog(null)
    }

    const job = current && dialog.busy ? dialog : null
    useLayoutEffect(() => {
        if (!job) {
            return
        }
        const controller = new AbortController()
        const { signal } = controller
        async function run() {
            const done = { ...job, busy: false, confirmed: false }
            try {
                const file = await readExport(job, signal)
                signal.throwIfAborted()
                downloadExport(file)
                const status = 'Скачивание началось. Файл ' + file.name
                setDialog({ ...done, status })
            } catch (problem) {
                if (signal.aborted) {
                    return
                }
                if (problem.status === 401 || problem.status === 403) {
                    unauthorized()
                    return
                }
                const error = getExportErrorByStatus(problem)
                setDialog({ ...done, error })
            }
        }
        run()
        return () => controller.abort()
    }, [job])

    function openExport(event) {
        if (!available || dialog) {
            return
        }
        const choices = getExportChoices(applied, detail)
        const origin = event?.currentTarget
        const target = choices.target
        const query = choices.queries[target]
        setDialog({
            applied, detail, choices, target, query, origin,
            format: 'csv', confirmed: false, busy: false
        })
    }

    function update(name, value) {
        const { choices, format, target, origin } = dialog
        const selected = name === 'target' ? value : target
        const query = choices.queries[selected]
        const confirmed = name === 'confirmed' && value === true
        const file = name === 'format' ? value : format
        if (!dialog.busy && query) {
            setDialog({
                applied, detail, choices, query, confirmed, busy: false,
                target: selected, format: file, origin
            })
        }
    }

    function submit(event) {
        event.preventDefault()
        const required = requiresPersonalData(dialog.query)
        if (dialog.busy || required && !dialog.confirmed) {
            return
        }
        const status = 'Формируем документ…'
        setDialog({ ...dialog, busy: true, status, error: undefined })
    }

    function cancel() {
        const status = 'Выгрузка отменена.'
        setDialog({ ...dialog, busy: false, status, confirmed: false })
    }

    const close = () => setDialog(null)
    const exportDialog = current
        ? { ...dialog, close, update, submit, cancel } : null
    return { openExport, exportDialog }
}
