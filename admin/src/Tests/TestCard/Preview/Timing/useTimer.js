import { useEffectEvent, useLayoutEffect, useState } from 'react'
import { getRemaining } from '../../../preview.js'

export function useTimer(response, refresh, disabled) {
    const initial = () => response ? getRemaining(response, 0) : {}
    const [remaining, setRemaining] = useState(initial)
    const expire = useEffectEvent(refresh)

    useLayoutEffect(() => {
        if (!response) {
            return
        }
        const { otherDeadlines, ...current } = response
        const { test_deadline, section_deadline, question_deadline } = current
        const question = response.state?.time_expired ? null : question_deadline
        const wait = response.assignment?.next_attempt_at
        const before = response.assignment?.start_before
        const deadlines = [test_deadline, section_deadline, question, wait]
        const active = deadlines.filter(Boolean)
        const start = Date.parse(response.server_time)
        const limits = active.map(end => Date.parse(end) - start)
        // Пока ждём state по другой позиции, продолжаем отсчёт для
        // текущего вопроса, раздела и теста без параллельных запросов.
        const deadline = before ?? otherDeadlines?.[0]?.deadline
        const refreshAt = deadline && !disabled
            ? Date.parse(deadline) - start
            : Infinity
        let timer

        function stop() {
            clearTimeout(timer)
            document.removeEventListener('visibilitychange', tick)
        }

        function tick(event) {
            clearTimeout(timer)
            const elapsed = performance.now() - response.timerOrigin
            const next = getRemaining(current, elapsed)
            setRemaining(next)
            // Во сне устройства performance.now() мог не продвинуться.
            const resumed = event && (wait || before) && !document.hidden
            const refreshDue = next.expired || elapsed >= refreshAt || resumed
            if (refreshDue || (!limits.length && refreshAt === Infinity)) {
                stop()
                if (refreshDue && !disabled) {
                    expire()
                }
                return
            }

            // У таймеров могут различаться доли секунды.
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

    return response ? remaining : {}
}
