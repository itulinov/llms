import React from 'react'
import Input from '../../../../../../../Input'
import styles from './CalendarYear.module.css'

export default function CalendarYear({ year, onChange }) {
    function apply(event) {
        const { value } = event.target
        const nextYear = Number(value)
        if (/^\d{1,4}$/.test(value) && nextYear >= 1) {
            onChange(nextYear)
        } else {
            event.target.value = year
        }
    }

    function confirm(event) {
        if (event.key === 'Enter') {
            event.preventDefault()
            event.currentTarget.blur()
        }
    }

    return (
        <Input
            className={styles.root}
            aria-label="Год"
            inputMode="numeric"
            maxLength={4}
            defaultValue={year}
            onBlur={apply}
            onKeyDown={confirm}
        />
    )
}
