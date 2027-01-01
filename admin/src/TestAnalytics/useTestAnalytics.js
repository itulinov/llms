import {
    useContext,
    useEffectEvent,
    useLayoutEffect,
    useState
} from 'react'
import { CardSession } from '../App/useCardSession.js'
import {
    prepareAnalytics,
    readAnalytics,
    readAnalyticsDetails,
    readAnalyticsOptions
} from './analyticsApi.js'
import { changeAnalyticsReport, getAnalyticsDraft } from './helpers.js'

function initialState(userId) {
    const draft = getAnalyticsDraft()
    const applied = prepareAnalytics(draft)
    return { userId, draft, applied }
}

function useQuery(read, query, onUnauthorized) {
    const [reply, setReply] = useState({})
    const unauthorized = useEffectEvent(onUnauthorized)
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
                    setReply({ query, data })
                }
            } catch (problem) {
                if (signal.aborted) {
                    return
                }
                if (problem.status === 401 || problem.status === 403) {
                    unauthorized()
                    return
                }
                const offline = problem instanceof TypeError ||
                    problem.name === 'AbortError'
                const error = offline
                    ? new Error('Не удалось связаться с сервером.') : problem
                setReply({ query, error })
            }
        }
        load()
        return () => controller.abort()
    }, [query, read])

    // Удаляем и скрытые данные закрытой детализации или прежней сессии.
    if (reply.query && reply.query !== query) {
        setReply({})
    }
    const current = query === reply.query
    const busy = Boolean(query && !current)
    const data = current ? reply.data : undefined
    const error = current ? reply.error : undefined
    return { query, data, busy, error }
}

function withReport(state, source, draft, notice) {
    try {
        const applied = prepareAnalytics(source)
        const old = state.applied
        const sameColumns = applied.report === old.report &&
            applied.group_by === old.group_by && applied.metric === old.metric
        if (sameColumns && old.sort) {
            applied.sort = old.sort
        }
        return { userId: state.userId, draft, applied, notice }
    } catch (issue) {
        return { ...state, issue }
    }
}

function switchReport(state, report, patch) {
    const removed = new Set()
    const source = changeAnalyticsReport(state.applied, report, removed)
    const draft = changeAnalyticsReport(state.draft, report, removed)
    const notice = removed.size
        ? 'Несовместимые фильтры и настройки периода сброшены.' : undefined
    const next = { ...source, ...patch }
    return withReport(state, next, { ...draft, ...patch }, notice)
}

function detailQuery(applied, params) {
    const { report, filters, period, timezone, interval, attempt_scope } = applied
    const { selection, detail_part, comparison_side, metric } = params
    const group_by = params.group_by ?? applied.group_by
    return {
        report, filters, period, timezone, interval, attempt_scope,
        group_by, selection, detail_part, comparison_side, metric, offset: 0
    }
}

export function useTestAnalytics({ enabled = true, onUnauthorized } = {}) {
    const { userId } = useContext(CardSession)
    const [saved, setState] = useState(() => initialState(userId))
    const state = saved.userId === userId ? saved : initialState(userId)
    if (state !== saved) {
        setState(state)
    }
    const { draft, applied, detail, lookup, issue, notice } = state
    const active = enabled && userId && !state.expired

    function unauthorized() {
        const clean = initialState(userId)
        setState({ ...clean, expired: true })
        onUnauthorized?.()
    }

    const main = useQuery(readAnalytics, active ? applied : null, unauthorized)
    const detailRequest = active ? detail : null
    const optionsRequest = active ? lookup : null
    const details = useQuery(readAnalyticsDetails, detailRequest, unauthorized)
    const options = useQuery(readAnalyticsOptions, optionsRequest, unauthorized)

    function change(transition) {
        setState(current => {
            if (current.userId !== userId || current.expired) {
                return current
            }
            return transition(current)
        })
    }

    function edit(fields) {
        change(current => {
            const next = { ...current.draft, ...fields }
            return {
                ...current, draft: next, issue: undefined, lookup: undefined
            }
        })
    }

    function apply() {
        change(current => withReport(current, current.draft, current.draft))
    }

    function selectReport(report, patch = {}) {
        change(current => switchReport(current, report, patch))
    }

    function reset() {
        const next = initialState(userId)
        change(() => next)
    }

    function changePage(fields) {
        change(current => {
            const next = { ...current.applied, ...fields }
            return { ...current, applied: next, detail: undefined }
        })
    }

    function openDetails(params) {
        change(current => {
            const next = detailQuery(current.applied, params)
            return { ...current, detail: next }
        })
    }

    function repeat(key, fields) {
        change(current => {
            if (!current[key]) {
                return current
            }
            const query = { ...current[key], ...fields }
            return { ...current, [key]: query }
        })
    }

    const page = offset => changePage({ offset })
    const sortBy = sort => changePage({ offset: 0, sort })
    const retry = () => repeat('applied')
    const pageDetails = offset => repeat('detail', { offset })
    const sortDetails = sort => repeat('detail', { offset: 0, sort })
    const retryDetails = () => repeat('detail')
    const closeDetails = () => change(row => ({ ...row, detail: undefined }))
    const searchOptions = lookup => change(row => ({ ...row, lookup }))
    const retryOptions = () => repeat('lookup')

    function refresh() {
        retry()
        retryDetails()
    }

    return {
        ...main, draft, applied, issue, notice, details, options,
        edit, apply, reset, selectReport, page, sortBy, retry, refresh,
        openDetails, pageDetails, sortDetails, retryDetails, closeDetails,
        searchOptions, retryOptions
    }
}
