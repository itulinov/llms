import { useEffect, useRef, useState } from 'react'
import { structureApi } from './structure-api'

const limit = 50
const empty = { items: [], total: 0, offset: 0 }

export function useInfiniteList(path, {
    slot = 'list', revision = 0, delay = 0, onUnauthorized
} = {}) {
    const cache = useRef(new Map())
    const [marker, setMarker] = useState(null)
    const [attempt, retry] = useState(0)
    const [status, setStatus] = useState({})
    const unauthorized = useRef(onUnauthorized)
    useEffect(() => { unauthorized.current = onUnauthorized })
    const key = JSON.stringify([slot, path, revision, attempt])

    useEffect(() => {
        if (!path || !marker) return
        const controller = new AbortController()
        const { signal } = controller
        let current = cache.current.get(slot)
        if (current?.path !== path) {
            current = { ...empty, path }
            cache.current.set(slot, current)
        }
        let pending = false
        const observer = new IntersectionObserver(([entry]) => {
            if (entry.isIntersecting) load()
        }, {
            root: marker.closest('[data-list-scroll]'),
            rootMargin: '0px 0px 200px'
        })

        async function load() {
            if (pending || signal.aborted) return
            pending = true
            observer.disconnect()
            setStatus({ key, busy: true })
            try {
                // Обновляем видимые строки вместе, чтобы сохранить фокус.
                const refresh = current.revision !== revision
                let offset = refresh ? 0 : current.offset
                const rows = new Map((refresh ? [] : current.items).map(row => [row.id, row]))
                let total, received
                do {
                    const url = path + (path.includes('?') ? '&' : '?') +
                        new URLSearchParams({ limit, offset })
                    const page = await structureApi(url, 'GET', undefined, signal)
                    if (signal.aborted) return
                    total = page.total
                    for (const row of page.items) rows.set(row.id, row)
                    received = page.items.length
                    offset += received
                    if (!received) break
                } while (offset < current.offset && offset < total)
                current = {
                    path, revision, offset, total,
                    more: received > 0 && offset < total,
                    items: [...rows.values()]
                }
                cache.current.set(slot, current)
                setStatus({ key })
                // После отрисовки проверяем, заполнилась ли область прокрутки.
                if (current.more) {
                    requestAnimationFrame(() => {
                        if (!signal.aborted) {
                            pending = false
                            observer.observe(marker)
                        }
                    })
                }
            } catch (error) {
                if (signal.aborted) return
                setStatus({ key, error: error.message })
                if ([401, 403].includes(error.status)) unauthorized.current?.()
            }
        }

        let timer
        if (current.revision !== revision) {
            setStatus({ key, busy: true })
            timer = setTimeout(load, current.offset ? 0 : delay)
        } else {
            setStatus({ key })
            if (current.more) observer.observe(marker)
        }
        return () => {
            clearTimeout(timer)
            controller.abort()
            observer.disconnect()
        }
    }, [key, path, slot, revision, delay, marker])

    const cached = cache.current.get(slot)
    return {
        ...(cached?.path === path ? cached : empty),
        marker: setMarker,
        busy: Boolean(path && (status.key !== key || status.busy)),
        error: status.key === key ? status.error : null,
        retry: () => retry(n => n + 1)
    }
}
