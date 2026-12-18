import React from 'react'
import Button from '../../../../../Button'
import CalendarYear from './CalendarYear'
import { months } from './helpers'
import Select from '../../../../../Select'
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

    function arrow(step, label) {
        const targetYear = year + Math.floor((index + step) / 12)
        return (
            <Button
                type="button"
                aria-label={label}
                disabled={targetYear < 1 || targetYear > 9999}
                onClick={() => move(step)}>
                <span aria-hidden="true" className={step > 0 ? styles.forward : undefined}>
                    {Math.abs(step) === 12 ? '«' : '‹'}
                </span>
            </Button>
        )
    }

    return (
        <div className={styles.root}>
            {arrow(-12, 'Предыдущий год')}
            {arrow(-1, 'Предыдущий месяц')}
            <div className={styles.title}>
                <div className={styles.month}>
                    <span aria-hidden="true">{months[index].slice(0, 3)}</span>
                    <Select aria-label="Месяц" value={index} onChange={changeMonth}>
                        {months.map((label, number) => (
                            <option key={label} value={number}>
                                {label}
                            </option>
                        ))}
                    </Select>
                </div>
                <CalendarYear key={year} year={year} onChange={changeYear} />
            </div>
            {arrow(1, 'Следующий месяц')}
            {arrow(12, 'Следующий год')}
        </div>
    )
}
