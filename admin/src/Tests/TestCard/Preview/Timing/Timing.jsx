import React from "react"
import { formatTime } from '../../../preview'
import styles from './Timing.module.css'

export default function Timing({ remaining, display, waiting }) {
    if (waiting) {
        const wait = formatTime(remaining.wait)
        return (
            <p className={styles.wait} role="timer">
                До следующей попытки — {wait}
            </p>
        )
    }

    if (!display?.show_timer) {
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
