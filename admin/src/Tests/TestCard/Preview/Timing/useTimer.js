import { useEffect, useEffectEvent, useState } from 'react'
import { getRemaining } from '../../../preview.js'

export function useTimer(response, refresh, paused) {
    const [remaining, setRemaining] = useState(() => getRemaining(response, 0))
    const expire = useEffectEvent(refresh)

    useEffect(() => {
        if (paused) {
            return
        }
        if (!response.test_deadline && !response.section_deadline) {
            const unlimited = getRemaining(response, 0)
            setRemaining(unlimited)
            return
        }

        function tick() {
            const elapsed = performance.now() - response.receivedAt
            const next = getRemaining(response, elapsed)
            setRemaining(next)
            if (next.expired) {
                clearInterval(timer)
                expire()
            }
        }
        const timer = setInterval(tick, 250)
        tick()
        document.addEventListener('visibilitychange', tick)
        return () => {
            clearInterval(timer)
            document.removeEventListener('visibilitychange', tick)
        }
    }, [response, paused])

    return remaining
}
