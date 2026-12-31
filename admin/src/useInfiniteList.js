import { useEffect, useRef, useState } from 'react'
import { structureApi } from './structure-api.js'

const limit = 50
const empty = { items: [], total: 0, offset: 0 }

export function useInfiniteList(path, {
    slot = 'list',
    revision = 0,
    delay = 0,
    onUnauthorized,
    getPageInfo,
    parse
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
        const options = { parse }
        const readPage = url => structureApi(url, 'GET', null, signal, options)
        let current = cache.current.get(slot)
        if (current?.path !== path) {
            current = { ...empty, path }
            cache.current.set(slot, current)
        }
        let pending = false

        function ready() {
            pending = false
            setStatus({ key, loadMore: current.more ? load : null })
        }

        async function load() {
            if (pending || signal.aborted) return
            pending = true
            setStatus({ key, busy: true })
            try {
                // Обновляем видимые строки вместе, чтобы сохранить фокус.
                const refresh = current.revision !== revision
                let offset = refresh ? 0 : current.offset
                const items = refresh ? [] : current.items
                const entries = items.map(row => [row.id, row])
                const rows = new Map(entries)
                let info = current.info
                let total = current.total
                let target = current.offset
                let received
                let restarted = false
                do {
                    const url = path + (path.includes('?') ? '&' : '?') +
                        new URLSearchParams({ limit, offset })
                    const page = await readPage(url)
                    if (signal.aborted) {
                        return
                    }
                    if (getPageInfo) {
                        info = getPageInfo(page, path, offset, limit)
                        // Сохраняем в DOM и последнюю загруженную строку,
                        // даже если новая версия вытеснила её на другую страницу.
                        if (current.offset && page.total > current.total) {
                            target = current.offset + page.total - current.total
                        }
                        // Новая запись в начале истории сдвигает все страницы.
                        // Перечитываем их вместе со сводкой с первого элемента.
                        if (offset && page.total !== total) {
                            if (restarted) {
                                const message = 'Список изменился. Обновите его.'
                                throw new Error(message)
                            }
                            restarted = true
                            rows.clear()
                            offset = 0
                            received = 0
                            total = page.total
                            continue
                        }
                    }
                    total = page.total
                    for (const row of page.items) rows.set(row.id, row)
                    received = page.items.length
                    offset += received
                    if (!received) break
                } while (offset < target && offset < total)
                current = {
                    path, revision, offset, total, info,
                    more: received > 0 && offset < total,
                    items: [...rows.values()]
                }
                cache.current.set(slot, current)
                ready()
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
            ready()
        }
        return () => {
            clearTimeout(timer)
            controller.abort()
        }
    }, [key, path, slot, revision, delay, marker, getPageInfo, parse])

    // Проверяем положение конца списка только после вывода новых строк в DOM.
    useEffect(() => {
        if (!marker || status.key !== key || !status.loadMore) {
            return
        }
        const root = marker.closest('[data-list-scroll]')
        const observer = new IntersectionObserver(([entry]) => {
            if (entry.isIntersecting) {
                observer.disconnect()
                status.loadMore()
            }
        }, { root, rootMargin: '0px 0px 200px' })
        observer.observe(marker)
        return () => observer.disconnect()
    }, [key, marker, status])

    const cached = cache.current.get(slot)
    return {
        ...(cached?.path === path ? cached : empty),
        marker: setMarker,
        busy: Boolean(path && (status.key !== key || status.busy)),
        error: status.key === key ? status.error : null,
        retry: () => retry(n => n + 1)
    }
}
