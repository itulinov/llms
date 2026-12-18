import React from 'react'
import { useState } from 'react'
import CalendarHeader from './CalendarHeader'
import CalendarDays from './CalendarDays'
import { getMonth, toISODate } from '../helpers'
import { useCalendarPosition } from './useCalendarPosition'
import styles from './Calendar.module.css'

export default function Calendar({ anchor, id, value, onChoose }) {
    const [month, setMonth] = useState(() => getMonth(value))
    const panel = useCalendarPosition(anchor)
    const selected = toISODate(value)

    return (
        <section ref={panel} id={id} className={styles.root} aria-label="Календарь" lang="ru">
            <div className={styles.content}>
                <CalendarHeader month={month} onChange={setMonth} />
                <CalendarDays month={month} selected={selected} onChoose={onChoose} />
            </div>
        </section>
    )
}
