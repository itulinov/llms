import React from 'react'
import Button from '../../../../../../Button'
import CalendarYear from './CalendarYear'
import { months } from './helpers'
import Select from '../../../../../../Select'
import styles from './CalendarHeader.module.css'

export default function CalendarHeader({ month, onChange }) {
    const year = month.getUTCFullYear()
    const index = month.getUTCMonth()

    function move(step) {
        const next = new Date(month)
        next.setUTCMonth(index + step)
        const nextYear = next.getUTCFullYear()
        if (nextYear >= 1 && nextYear <= 9999) {
            onChange(next)
        }
    }

    function changeMonth(event) {
        const next = new Date(month)
        next.setUTCMonth(Number(event.target.value))
        onChange(next)
    }

    function changeYear(nextYear) {
        const next = new Date(month)
        next.setUTCFullYear(nextYear)
        onChange(next)
    }

    return (
        <div className={styles.root}>
            <Button
                type="button"
                aria-label="Предыдущий месяц"
                onClick={() => move(-1)}>
                ‹
            </Button>
            <Select aria-label="Месяц" value={index} onChange={changeMonth}>
                {months.map((label, number) => (
                    <option key={label} value={number}>
                        {label}
                    </option>
                ))}
            </Select>
            <CalendarYear key={year} year={year} onChange={changeYear} />
            <Button
                type="button"
                aria-label="Следующий месяц"
                onClick={() => move(1)}>
                ›
            </Button>
        </div>
    )
}
