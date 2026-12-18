import React from 'react'
import { useId, useRef } from 'react'
import Input from '../../../Input'
import Button from '../../../Button'
import Calendar from './Calendar'
import { displayDate, setDateValidity, toISODate } from './helpers'
import { useDateCalendar } from './useDateCalendar'
import styles from './DateField.module.css'

export default function DateField({ label, value, onChange, required }) {
    const id = useId()
    const controls = useRef(null)
    const { expanded, root, trigger, toggle, close } = useDateCalendar()
    const date = displayDate(value)
    const triggerLabel = 'Открыть календарь: ' + label
    const invalid = Boolean(value && !toISODate(value))

    function change(event) {
        const text = event.target.value
        onChange(toISODate(text) || text)
    }

    function choose(isoDate) {
        onChange(isoDate)
        close(true)
    }

    const calendar = expanded ? (
        <Calendar anchor={controls} id={id + '-calendar'} value={value} onChoose={choose} />
    ) : null

    const connectInput = (element) => setDateValidity(element, invalid)

    return (
        <div className={styles.root} ref={root}>
            <label htmlFor={id}>{label}</label>
            <div ref={controls} className={styles.controls}>
                <Input
                    id={id}
                    ref={connectInput}
                    className={styles.input}
                    value={date}
                    onChange={change}
                    placeholder="дд.мм.гггг"
                    required={required}
                />
                <Button
                    type="button"
                    ref={trigger}
                    className={styles.trigger}
                    aria-label={triggerLabel}
                    aria-expanded={expanded}
                    aria-controls={expanded ? id + '-calendar' : undefined}
                    onClick={toggle}>
                    <span className={styles.icon} aria-hidden="true" />
                </Button>
            </div>
            {calendar}
        </div>
    )
}
