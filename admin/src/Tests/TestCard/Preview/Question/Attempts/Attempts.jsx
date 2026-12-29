import React from "react"
import Button from '../../../../../Button'
import { getAttemptMessageByState, hasInput } from '../helpers'
import styles from './Attempts.module.css'

export default function Attempts({ player }) {
    const { state, draft, disabled, attempt } = player
    const limit = state.question.max_attempts
    if (state.time_expired) {
        return (
            <p className={styles.expired} role="status">Время ответа истекло</p>
        )
    }

    if (!limit || limit === 1) {
        return null
    }

    const { attempts_used, attempts_remaining, answer_locked } = state
    const number = answer_locked ? attempts_used : attempts_used + 1
    const title = number ? 'Попытка ' + number + ' из ' + limit : ''
    const message = getAttemptMessageByState(state)
    const blocked = disabled || answer_locked || !hasInput(draft)

    function submit(event) {
        // Быстрый ответ сервера может разблокировать кнопку до второго клика.
        if (event.detail <= 1) {
            attempt()
        }
    }

    return (
        <div className={styles.attempts}>
            <div role="status" aria-atomic="true">
                <strong>{title}</strong>
                <p>Осталось попыток — {attempts_remaining}</p>
                <p>{message}</p>
            </div>
            <Button type="button" disabled={blocked} onClick={submit}>
                Ответить
            </Button>
        </div>
    )
}
