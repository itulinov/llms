import React from "react"
import { formatTime } from '../../../preview'
import { useTimer } from './useTimer'
import styles from './Timing.module.css'

export default function Timing({ response, refresh, paused }) {
    const remaining = useTimer(response, refresh, paused)
    if (!response.state.display.show_timer) {
        return null
    }
    const test = formatTime(remaining.test)
    const section = formatTime(remaining.section)
    if (!test && !section) {
        return null
    }
    const overall = test ? 'Тест ' + test : ''
    const part = section ? 'Раздел ' + section : ''

    return (
        <div className={styles.timers} role="timer" aria-label="Осталось времени">
            <span>{overall}</span>
            <span>{part}</span>
        </div>
    )
}
