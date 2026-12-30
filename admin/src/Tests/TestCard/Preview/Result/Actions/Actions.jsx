import React from "react"
import Button from '../../../../../Button'
import Timing from '../../Timing'
import styles from './Actions.module.css'

export default function Actions({ player }) {
    const { assignment, begin, disabled, remaining, finalize } = player
    const restart = assignment ? 'Запустить заново' : 'Пройти ещё раз'
    const waiting = Boolean(assignment?.next_attempt_at)
    const ready = assignment?.can_start_next && !disabled
    const button = React.useRef(null)
    const wasWaiting = React.useRef(waiting)

    React.useLayoutEffect(() => {
        const lostFocus = document.activeElement === document.body
        if (wasWaiting.current && ready && lostFocus) {
            button.current.focus()
        }
        wasWaiting.current = waiting
    }, [waiting, ready])

    if (!assignment || assignment.is_final) {
        return (
            <Button type="button" onClick={begin} disabled={disabled}>
                {restart}
            </Button>
        )
    }

    const proceed = waiting ? player.advanceWait : player.nextAttempt
    const blocked = waiting ? disabled : !ready
    const label = waiting
        ? 'Перейти к следующей доступной попытке'
        : 'Следующая попытка'

    return (
        <div className={styles.actions}>
            <p role="status">
                Осталось прохождений — {assignment.attempts_remaining}
            </p>
            <Timing remaining={remaining} waiting={waiting} />
            <div className={styles.buttons}>
                <Button ref={button} type="button" onClick={proceed}
                    disabled={blocked}>
                    {label}
                </Button>
                <Button type="button" className={styles.secondary}
                    onClick={finalize} disabled={disabled}>
                    Завершить назначение
                </Button>
                <Button type="button" className={styles.secondary}
                    onClick={begin} disabled={disabled}>
                    {restart}
                </Button>
            </div>
        </div>
    )
}
