import React from 'react'
import Button from '../../../../../Button'
import { getDays, todayISO } from '../../helpers'
import styles from './CalendarDays.module.css'

const weekdays = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']
const fullDate = new Intl.DateTimeFormat('ru-RU', {
    dateStyle: 'full',
    timeZone: 'UTC'
})

export default function CalendarDays({ month, selected, onChoose }) {
    const days = getDays(month)
    const today = todayISO()

    return (
        <div className={styles.root}>
            {weekdays.map((day) => (
                <span key={day} className={styles.weekday}>
                    {day}
                </span>
            ))}
            {days.map((date, index) => {
                if (!date) {
                    return <span key={index} aria-hidden="true" />
                }
                const value = date.toISOString().slice(0, 10)
                const current = value === today ? 'date' : undefined
                return (
                    <Button
                        key={value}
                        type="button"
                        className={styles.day}
                        data-outside={date.getUTCMonth() !== month.getUTCMonth()}
                        aria-label={fullDate.format(date)}
                        aria-current={current}
                        aria-pressed={value === selected}
                        onClick={() => onChoose(value)}>
                        <span>{date.getUTCDate()}</span>
                    </Button>
                )
            })}
        </div>
    )
}
