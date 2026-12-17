import { useEffect, useRef, useState } from 'react'

export function useDateCalendar() {
    const [expanded, setExpanded] = useState(false)
    const root = useRef(null)
    const trigger = useRef(null)

    function close(restoreFocus) {
        setExpanded(false)
        if (restoreFocus) {
            trigger.current?.focus()
        }
    }

    function toggle() {
        setExpanded(!expanded)
    }

    useEffect(() => {
        if (!expanded) {
            return
        }

        function dismissOutside(event) {
            if (!root.current?.contains(event.target)) {
                close(false)
            }
        }

        function escape(event) {
            if (event.key === 'Escape') {
                event.preventDefault()
                event.stopPropagation()
                close(true)
            }
        }

        document.addEventListener('pointerdown', dismissOutside)
        document.addEventListener('keydown', escape, true)
        return () => {
            document.removeEventListener('pointerdown', dismissOutside)
            document.removeEventListener('keydown', escape, true)
        }
    }, [expanded])

    return { expanded, root, trigger, toggle, close }
}
