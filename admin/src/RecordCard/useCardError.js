import { useId, useLayoutEffect, useRef, useState } from 'react'

export function useCardError(setPage, onUnauthorized, findField) {
    const form = useRef(null)
    const errorId = useId()
    const [issue, setIssue] = useState(null)

    function reportError(problem) {
        if (problem.status === 401 || problem.status === 403) {
            onUnauthorized?.()
        }
        const field = problem.field
        const hasField = typeof field === 'string' && field && form.current
        const target = hasField ? findField(form.current, field) : null
        const section = target?.closest('[data-page]')
        if (section) {
            setPage(section.dataset.page)
        }
        const timeout = problem.name === 'AbortError'
        const offline = problem instanceof TypeError || timeout
        const unavailable = 'Не удалось связаться с сервером.'
        const message = offline ? unavailable : problem.message
        setIssue({ message, target })
    }

    // К моменту фокусировки нужный раздел видим, а форма уже доступна.
    useLayoutEffect(() => {
        const target = issue?.target
        if (!target) {
            return
        }
        const invalid = target.getAttribute('aria-invalid')
        target.setAttribute('aria-invalid', 'true')
        target.setAttribute('aria-describedby', errorId)
        target.scrollIntoView({ block: 'center', inline: 'nearest' })
        target.focus({ preventScroll: true })
        return () => {
            target.removeAttribute('aria-describedby')
            if (invalid === null) {
                target.removeAttribute('aria-invalid')
                return
            }
            target.setAttribute('aria-invalid', invalid)
        }
    }, [issue, errorId])

    const clearError = () => setIssue(null)
    return { form, errorId, error: issue?.message, reportError, clearError }
}
