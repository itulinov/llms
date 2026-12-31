import { useEffectEvent, useLayoutEffect, useMemo, useState } from 'react'
import { getResultPageSize, getResultPages } from './helpers.js'
import {
    readResultAttempt,
    readResultAttempts,
    readResultEvents,
    readResultQuestions
} from './resultApi.js'

// Отдельный запрос на каждом уровне. Смена его параметров сразу скрывает
// прежние данные и отменяет все зависимые запросы до отрисовки.
function useResultQuery(read, query, onUnauthorized) {
    const [state, setState] = useState({})
    const [version, setVersion] = useState(0)
    const unauthorized = useEffectEvent(() => onUnauthorized?.())

    useLayoutEffect(() => {
        if (!query) {
            return
        }
        const controller = new AbortController()
        const { signal } = controller
        async function load() {
            try {
                const data = await read(query, signal)
                if (!signal.aborted) {
                    setState({ query, version, data })
                }
            } catch (problem) {
                if (signal.aborted) {
                    return
                }
                if (problem.status === 401 || problem.status === 403) {
                    unauthorized()
                }
                const offline = problem instanceof TypeError ||
                    problem.name === 'AbortError'
                const error = offline
                    ? 'Не удалось связаться с сервером.'
                    : problem.message
                setState({ query, version, error })
            }
        }
        load()
        return () => controller.abort()
    }, [query, version, read])

    const current = state.query === query && state.version === version
    const data = current ? state.data : undefined
    const error = current ? state.error : undefined
    const busy = Boolean(query && !current)
    const retry = () => setVersion(value => value + 1)
    return { data, error, busy, retry, offset: query?.offset }
}

function initialSelection(saved) {
    const index = (saved?.credited_attempt_number ?? 1) - 1
    const size = getResultPageSize()
    const attemptsOffset = index - index % size
    return {
        id: saved?.id, attemptId: saved?.credited_attempt_id,
        sectionId: null, itemId: null,
        attemptsOffset, questionsOffset: 0, eventsOffset: 0
    }
}

export function useResultDetails(saved, page, onUnauthorized) {
    const [selection, setSelection] = useState(() => initialSelection(saved))
    if (selection.id !== saved?.id) {
        const next = initialSelection(saved)
        setSelection(next)
    }
    const { attemptId, sectionId, itemId } = selection
    const { attemptsOffset, questionsOffset, eventsOffset } = selection
    const pages = getResultPages()
    const list = page === pages.attempts
    const protocol = page === pages.protocol
    const details = protocol || page === pages.sections

    const history = useMemo(() => {
        const limit = getResultPageSize()
        return saved && list ? { saved, offset: attemptsOffset, limit } : null
    }, [saved, list, attemptsOffset])
    const attempts = useResultQuery(readResultAttempts, history, onUnauthorized)

    const detail = useMemo(() => {
        return saved && details ? { saved, attemptId } : null
    }, [saved, details, attemptId])
    const selected = useResultQuery(readResultAttempt, detail, onUnauthorized)
    const attempt = selected.data

    const filter = useMemo(() => {
        const offset = questionsOffset
        return protocol && attempt ? { saved, attempt, sectionId, offset } : null
    }, [saved, protocol, attempt, sectionId, questionsOffset])
    const questions = useResultQuery(readResultQuestions, filter, onUnauthorized)
    const question = questions.data?.items.find(row => row.item_id === itemId)

    const item = useMemo(() => {
        const offset = eventsOffset
        return question ? { saved, attempt, question, offset } : null
    }, [saved, attempt, question, eventsOffset])
    const events = useResultQuery(readResultEvents, item, onUnauthorized)

    function change(fields) {
        setSelection(current => {
            return current === selection ? { ...current, ...fields } : current
        })
    }

    function selectAttempt(id) {
        if (id !== attemptId) {
            change({
                attemptId: id, sectionId: null, itemId: null,
                questionsOffset: 0, eventsOffset: 0
            })
        }
    }

    function selectSection(id) {
        const sectionId = id?.toLowerCase() ?? null
        change({
            sectionId, questionsOffset: 0, itemId: null, eventsOffset: 0
        })
    }

    function showQuestions(offset) {
        change({ questionsOffset: offset, itemId: null, eventsOffset: 0 })
    }

    const selectQuestion = id => change({ itemId: id, eventsOffset: 0 })
    const showAttempts = offset => change({ attemptsOffset: offset })
    const showEvents = offset => change({ eventsOffset: offset })
    return {
        attemptId, sectionId, itemId, attempts, selected, questions, question,
        events, selectAttempt, selectSection, selectQuestion,
        showAttempts, showQuestions, showEvents
    }
}
