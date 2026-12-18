import { useLayoutEffect, useRef } from 'react'

export function useCalendarPosition(anchor) {
    const panel = useRef(null)

    useLayoutEffect(() => {
        const element = panel.current
        const gap = 8

        function position() {
            const field = anchor.current.getBoundingClientRect()
            const width = element.offsetWidth
            const left = Math.max(gap, Math.min(field.left, document.documentElement.clientWidth - width - gap))
            const below = window.innerHeight - field.bottom - gap * 2
            const above = field.top - gap * 2
            const up = below < element.firstElementChild.scrollHeight && above > below

            element.dataset.above = up
            element.style.left = left + 'px'
            element.style.top = (up ? field.top - gap : field.bottom + gap) + 'px'
            element.style.setProperty('--available', Math.max(0, up ? above : below) + 'px')
            element.style.setProperty('--pointer', field.left + field.width / 2 - left + 'px')
        }

        position()
        window.addEventListener('resize', position)
        document.addEventListener('scroll', position, true)
        return () => {
            window.removeEventListener('resize', position)
            document.removeEventListener('scroll', position, true)
        }
    }, [anchor])

    return panel
}
