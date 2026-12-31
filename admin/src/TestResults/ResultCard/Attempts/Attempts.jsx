import React from "react"
import Button from '../../../Button'
import { getAttemptPageSize } from '../../helpers'
import AttemptDetails from './AttemptDetails'
import AttemptRow from './AttemptRow'
import styles from './Attempts.module.css'

export default function Attempts({ model }) {
    const { attempts, attemptId, showAttempts, selectAttempt } = model
    const { offset, data } = attempts
    const { items, total } = data
    const size = getAttemptPageSize()
    const start = offset + 1
    const end = offset + items.length
    const first = !offset
    const last = end >= total
    const previous = () => showAttempts(offset - size)
    const next = () => showAttempts(end)
    const selected = items.find(row => row.id === attemptId)
    const choice = { attemptId, selectAttempt }

    return (
        <section className={styles.history} aria-label="Попытки прохождения">
            <div className={styles.pages}>
                <h2>Попытки прохождения</h2>
                <span role="status">{start}–{end} из {total}</span>
                <Button onClick={previous} hidden={first}>Назад</Button>
                <Button onClick={next} hidden={last}>Далее</Button>
            </div>
            <div className={styles.rows} role="group" aria-label="Выбор попытки">
                {items.map(row => (
                    <AttemptRow key={row.id} row={row} {...choice} />
                ))}
            </div>
            <AttemptDetails row={selected} model={model} />
        </section>
    )
}
