import { useLayoutEffect, useRef, useState } from 'react'
import { getTestNumberText } from '../Tests/numbers.js'
import { getMemberQuery, hasMetricChanged } from './Details/helpers.js'

function detailQuery(applied, params) {
    const { report, filters, period, timezone, interval, attempt_scope } = applied
    const { selection, detail_part, comparison_side, metric } = params
    const group_by = params.group_by ?? applied.group_by
    return {
        report, filters, period, timezone, interval, attempt_scope,
        group_by, selection, detail_part, comparison_side, metric, offset: 0
    }
}

function useChangeNotice(source, request) {
    const { data, query } = request
    const [last, remember] = useState(null)
    if (!query || last && last.source !== source) {
        if (last) {
            remember(null)
        }
        return false
    }
    if (!data) {
        return false
    }
    const same = last && last.part === query.detail_part &&
        last.side === query.comparison_side && last.metric === query.metric
    const total = getTestNumberText(data.total)
    if (!same) {
        remember({
            source, total, metric: query.metric, part: query.detail_part,
            side: query.comparison_side
        })
    }
    return Boolean(same && last.total !== total) ||
        hasMetricChanged(source?.metric, data.metric)
}

export function useAnalyticsDetails({ state, request, change, repeat }) {
    const { detailSource, parentDetail } = state
    const participant = parentDetail ? state.detail.filters.collaborator_ids[0]
        : undefined
    const changed = useChangeNotice(detailSource, request)
    const details = { ...request, source: detailSource, participant, changed }

    function openDetails(params, source) {
        change(current => {
            const detail = detailQuery(current.applied, params)
            const detailSource = source ?? current.detailSource
            return { ...current, detail, detailSource, parentDetail: undefined }
        })
    }

    function openParticipant(id) {
        const detail = getMemberQuery(request, id)
        if (detail) {
            change(current => {
                if (current.detail !== request.query) {
                    return current
                }
                return { ...current, parentDetail: current.detail, detail }
            })
        }
    }

    function backToParticipants() {
        change(current => ({
            ...current, detail: current.parentDetail, parentDetail: undefined
        }))
    }

    function closeDetails() {
        change(current => ({
            ...current, detail: undefined, detailSource: undefined,
            parentDetail: undefined
        }))
    }

    const pageDetails = offset => repeat('detail', { offset })
    const sortDetails = sort => repeat('detail', { offset: 0, sort })
    const retryDetails = () => repeat('detail')
    return {
        details, openDetails, pageDetails, sortDetails, retryDetails,
        closeDetails, openParticipant, backToParticipants
    }
}

export function useDetailsDialog(analytics) {
    const { details, fallbackFocus } = analytics
    const dialog = useRef(null)
    const close = useRef(null)
    useLayoutEffect(() => {
        const node = dialog.current
        const origin = document.activeElement
        const parent = origin.closest('dialog')
        node.showModal()
        return () => {
            node.close()
            requestAnimationFrame(() => {
                if (document.activeElement !== document.body) {
                    return
                }
                const control = parent?.querySelector('button:enabled')
                const fallback = control?.isConnected ? control :
                    fallbackFocus.current
                const available = origin !== document.body &&
                    origin.isConnected && !origin.disabled
                const target = available ? origin : fallback
                target?.focus({ preventScroll: true })
            })
        }
    }, [fallbackFocus])

    useLayoutEffect(() => {
        // Ответ мог прийти уже после закрытия карточки и удалить её строку.
        if (document.activeElement === document.body) {
            close.current.focus({ preventScroll: true })
        }
    }, [details.data, details.query])
    return { dialog, close }
}
