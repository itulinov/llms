import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { readVersion } from '../../../publication.js'

export function useVersionDetails(selection, close) {
    const { row, origin, onUnauthorized } = selection
    const dialog = useRef(null)
    const [record, setRecord] = useState(null)
    const [error, setError] = useState('')
    const [attempt, setAttempt] = useState(0)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => {
            node.close()
            origin.focus({ preventScroll: true })
        }
    }, [origin])

    useEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        async function load() {
            try {
                const details = await readVersion(row, signal)
                if (!signal.aborted) {
                    setRecord(details)
                }
            } catch (problem) {
                if (signal.aborted) {
                    return
                }
                if (problem.status === 401 || problem.status === 403) {
                    onUnauthorized()
                    return
                }
                const message = problem.status
                    ? problem.message
                    : 'Не удалось загрузить версию теста.'
                setError(message)
            }
        }
        load()
        return () => controller.abort()
    }, [row, attempt, onUnauthorized])

    function dismiss(event) {
        event.preventDefault()
        event.stopPropagation()
        close()
    }

    function retry() {
        setError('')
        setAttempt(value => value + 1)
    }

    return { dialog, dismiss, record, error, retry }
}
