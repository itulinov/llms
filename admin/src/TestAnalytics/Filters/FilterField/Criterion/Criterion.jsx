import React from "react"
import Input from '../../../../Input'
import { getTestNumberText } from '../../../../Tests/numbers'
import styles from './Criterion.module.css'

export default function Criterion({ field, update }) {
    const { name, label, value, range, dates } = field
    if (!range && !dates) {
        const text = Array.isArray(value)
            ? value.join(' ') : getTestNumberText(value)
        const change = event => update(name, event.target.value)
        return (
            <label className={styles.input}>
                {label}
                <Input name={name} value={text} onChange={change} />
            </label>
        )
    }

    const low = dates ? 'from' : 'min'
    const high = dates ? 'to' : 'max'
    const min = getTestNumberText(value[low])
    const max = getTestNumberText(value[high])
    const type = dates ? 'date' : 'text'
    const style = dates ? styles.dates : styles.range
    const upper = dates ? 'По' : 'До'
    function change(event) {
        const { name: bound, value: text } = event.target
        const next = { ...value, [bound]: text }
        if (!text) {
            delete next[bound]
        }
        const empty = !next[low] && !next[high]
        update(name, empty ? '' : next)
    }

    return (
        <fieldset className={style}>
            <legend>{label}</legend>
            <label className={styles.input}>От
                <Input name={low} type={type} value={min}
                    onChange={change} />
            </label>
            <label className={styles.input}>{upper}
                <Input name={high} type={type} value={max}
                    onChange={change} />
            </label>
        </fieldset>
    )
}
