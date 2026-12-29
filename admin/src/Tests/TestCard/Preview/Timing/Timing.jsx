import React from "react"
import { formatTime } from '../../../preview'
import { useTimer } from './useTimer'
import styles from './Timing.module.css'

export default function Timing({ player }) {
    const { response, refresh, disabled } = player
    const remaining = useTimer(response, refresh, disabled)
    if (!response.state.display.show_timer) {
        return null
    }
    const test = formatTime(remaining.test)
    const section = formatTime(remaining.section)
    const question = formatTime(remaining.question)
    if (!test && !section && !question) {
        return null
    }
    const overall = test ? 'Тест ' + test : ''
    const part = section ? 'Раздел ' + section : ''
    const current = question ? 'Вопрос ' + question : ''

    return (
        <div className={styles.timers} role="timer" aria-label="Осталось времени">
            <span>{overall}</span>
            <span>{part}</span>
            <span>{current}</span>
        </div>
    )
}
