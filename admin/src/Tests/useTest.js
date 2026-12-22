import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { getTestState, isTestChanged, newTest } from './helpers.js'
import { createTestRequests, readTest } from './testSave.js'

function initialState(id) {
    if (id) {
        return {}
    }
    const record = newTest()
    return getTestState({ record })
}

export function useTest(props) {
    const { initialId, onBusy, onDirty, onSaved, onUnauthorized } = props
    const [state, setState] = useState(() => initialState(initialId))
    const [busy, setBusy] = useState(false)
    const [prompt, setPrompt] = useState(null)
    const [issue, setIssue] = useState(null)
    const [notice, setNotice] = useState('')
    const requests = useRef(null)
    const { saved, original, draft, questions } = state
    const card = draft ?? original
    const dirty = Boolean(draft)

    useEffect(() => {
        onDirty(dirty)
    }, [dirty, onDirty])

    function onError(problem) {
        if (problem.status === 401 || problem.status === 403) {
            onUnauthorized?.()
        }
        setIssue(problem)
    }

    const loadFailed = useEffectEvent(onError)
    useEffect(() => {
        const current = createTestRequests()
        const { signal } = current
        requests.current = current
        async function load() {
            try {
                const record = await readTest(initialId, signal)
                if (!signal.aborted) {
                    const next = getTestState({ record })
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
        return current.abort
    }, [initialId])

    function update(name, value) {
        setState(previous => {
            const before = previous.draft ?? previous.original
            const next = { ...before, [name]: value }
            const changed = isTestChanged(previous.original, next)
            return { ...previous, draft: changed ? next : null }
        })
        setIssue(null)
        setNotice('')
    }

    function save(event) {
        event?.preventDefault()
        const origin = document.activeElement
        function ask(options) {
            return new Promise(resolve => {
                function answer(confirmed) {
                    setPrompt(null)
                    resolve(confirmed)
                }
                setPrompt({ ...options, origin, answer })
            })
        }

        function apply(result) {
            const next = getTestState(result, { card, questions })
            setState(next)
            onSaved()
            if (result.keepDraft) {
                setNotice('Тест уже создан. Проверьте и сохраните правки.')
            }
            if (result.written) {
                setNotice('Тест сохранён')
            }
        }

        function changeBusy(value) {
            setBusy(value)
            onBusy(value)
            if (value) {
                setIssue(null)
                setNotice('')
            }
        }
        return requests.current.save({
            saved, card, ask, onBusy: changeBusy, onSaved: apply, onError
        })
    }

    return {
        saved, card, draft, questions, update, save, busy, dirty,
        prompt, issue, notice
    }
}
