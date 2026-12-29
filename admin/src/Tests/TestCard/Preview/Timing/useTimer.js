import { useEffectEvent, useLayoutEffect, useState } from 'react'
import { getRemaining } from '../../../preview.js'

export function useTimer(response, refresh, disabled) {
    const [remaining, setRemaining] = useState(() => getRemaining(response, 0))
    const expire = useEffectEvent(refresh)

    useLayoutEffect(() => {
        const { otherDeadlines, ...current } = response
        const { test_deadline, section_deadline, question_deadline } = current
        const question = response.state.time_expired ? null : question_deadline
        const deadlines = [test_deadline, section_deadline, question]
        const active = deadlines.filter(Boolean)
        const start = Date.parse(response.server_time)
        const limits = active.map(end => Date.parse(end) - start)
        // Пока ждём state по другой позиции, продолжаем отсчёт для
        // текущего вопроса, раздела и теста без параллельных запросов.
        const other = !disabled && otherDeadlines?.[0]?.deadline
        const refreshAt = other ? Date.parse(other) - start : Infinity
        let timer

        function stop() {
            clearTimeout(timer)
            document.removeEventListener('visibilitychange', tick)
        }

        function tick() {
            clearTimeout(timer)
            const elapsed = performance.now() - response.timerOrigin
            const next = getRemaining(current, elapsed)
            setRemaining(next)
            const refreshDue = next.expired || elapsed >= refreshAt
            if (refreshDue || (!limits.length && !other)) {
                stop()
                if (refreshDue && !disabled) {
                    expire()
                }
                return
            }

            // У трёх таймеров могут различаться доли секунды.
            const delays = limits.map(end => (end - elapsed) % 1000 || 1000)
            const nearest = Math.min(refreshAt - elapsed, ...delays)
            const delay = Math.ceil(nearest)
            // Срок другого вопроса может превышать предел setTimeout
            // в миллисекундах, когда на экране нет секундного отсчёта.
            const timeout = Math.min(delay, 2147483647)
            timer = setTimeout(tick, timeout)
        }

        document.addEventListener('visibilitychange', tick)
        tick()
        return stop
    }, [response, disabled])

    return remaining
}
