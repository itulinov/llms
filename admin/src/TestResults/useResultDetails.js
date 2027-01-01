import { useEffectEvent, useLayoutEffect, useMemo, useState } from 'react'
import { getTestNumberText } from '../Tests/numbers.js'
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

function initialSelection(saved, target) {
    if (saved && target?.result_id === saved.id && target.attempt_id) {
        // У выдачи раздел известен и без фильтра. Ранг в общем протоколе
        // и ранг внутри раздела могут различаться, в том числе до 013.
        const filter = target.item_id ? target.protocol_section_id :
            target.section_id
        const sectionId = filter?.toLowerCase() ?? null
        const sequence = getTestNumberText(target.sequence_number)
        const offset = getTestNumberText(target.event_offset)
        const eventsOffset = offset ? BigInt(offset) : 0
        return {
            id: saved.id, attemptId: target.attempt_id, sectionId,
            itemId: target.item_id ?? null, attemptsOffset: target.attempt_offset,
            questionsOffset: target.question_offset ?? 0, eventsOffset,
            questionTarget: target, sequence
        }
    }
    const index = (saved?.credited_attempt_number ?? 1) - 1
    const size = getResultPageSize()
    const attemptsOffset = index - index % size
    return {
        id: saved?.id, attemptId: saved?.credited_attempt_id,
        sectionId: null, itemId: null,
        attemptsOffset, questionsOffset: 0, eventsOffset: 0
    }
}

export function useResultDetails(saved, page, options) {
    const { target, onUnauthorized } = options
    const [choice, setSelection] = useState(() => initialSelection(saved, target))
    const selection = choice.id === saved?.id ? choice :
        initialSelection(saved, target)
    if (selection !== choice) {
        setSelection(selection)
    }
    const { attemptId, sectionId, itemId } = selection
    const { questionTarget, sequence } = selection
    const { attemptsOffset, questionsOffset, eventsOffset } = selection
    const pages = getResultPages()
    const list = page === pages.attempts
    const protocol = page === pages.protocol
    const details = protocol || page === pages.sections

    const history = useMemo(() => {
        const limit = getResultPageSize()
        const offset = attemptsOffset
        const expected = offset === target?.attempt_offset ? target : null
        return saved && list ? { saved, offset, limit, expected } : null
    }, [saved, list, attemptsOffset, target])
    const attempts = useResultQuery(readResultAttempts, history, onUnauthorized)

    const detail = useMemo(() => {
        const expected = attemptId === target?.attempt_id ? target : null
        return saved && details ? { saved, attemptId, expected } : null
    }, [saved, details, attemptId, target])
    const selected = useResultQuery(readResultAttempt, detail, onUnauthorized)
    const attempt = selected.data

    const filter = useMemo(() => {
        const offset = questionsOffset
        const expected = questionTarget
        const query = { saved, attempt, sectionId, offset, expected }
        return protocol && attempt ? query : null
    }, [saved, protocol, attempt, sectionId, questionsOffset, questionTarget])
    const questions = useResultQuery(readResultQuestions, filter, onUnauthorized)
    const question = questions.data?.items.find(row => row.item_id === itemId)

    const item = useMemo(() => {
        const offset = eventsOffset
        return question ? { saved, attempt, question, offset, sequence } : null
    }, [saved, attempt, question, eventsOffset, sequence])
    const events = useResultQuery(readResultEvents, item, onUnauthorized)

    function change(fields) {
        setSelection(current => {
            return current === selection
                ? { ...current, sequence: undefined, ...fields } : current
        })
    }

    function selectAttempt(id) {
        if (id !== attemptId) {
            change({
                attemptId: id, sectionId: null, itemId: null,
                questionTarget: null,
                questionsOffset: 0, eventsOffset: 0
            })
        }
    }

    function selectSection(id) {
        const sectionId = id?.toLowerCase() ?? null
        showQuestions(0, sectionId)
    }

    function showQuestions(offset, filter = sectionId) {
        change({
            questionsOffset: offset, itemId: null, eventsOffset: 0,
            sectionId: filter, questionTarget: null
        })
    }

    const selectQuestion = id => change({ itemId: id, eventsOffset: 0 })
    const showAttempts = offset => change({ attemptsOffset: offset })
    const showEvents = offset => change({ eventsOffset: offset })
    return {
        attemptId, sectionId, itemId, attempts, selected, questions, question,
        events, sequence, selectAttempt, selectSection, selectQuestion,
        showAttempts, showQuestions, showEvents
    }
}
