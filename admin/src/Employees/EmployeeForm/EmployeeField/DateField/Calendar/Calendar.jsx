import React from 'react'
import { useState } from 'react'
import CalendarHeader from './CalendarHeader'
import CalendarDays from './CalendarDays'
import { getMonth, toISODate } from '../helpers'
import styles from './Calendar.module.css'

export default function Calendar({ id, value, onChoose }) {
    const [month, setMonth] = useState(() => getMonth(value))
    const selected = toISODate(value)

    return (
        <section id={id} className={styles.root} aria-label="Календарь" lang="ru">
            <CalendarHeader month={month} onChange={setMonth} />
            <CalendarDays month={month} selected={selected} onChoose={onChoose} />
        </section>
    )
}
