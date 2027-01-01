import React from "react"
import Input from '../../../../Input'
import { getTestNumberText } from '../../../../Tests/numbers'
import styles from './Criterion.module.css'

export default function Criterion({ field, update }) {
    const { name, label, value, range } = field
    if (!range) {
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

    const min = getTestNumberText(value.min)
    const max = getTestNumberText(value.max)
    function change(event) {
        const { name: bound, value: text } = event.target
        const next = { ...value, [bound]: text }
        if (!text) {
            delete next[bound]
        }
        const empty = next.min == null && next.max == null
        update(name, empty ? '' : next)
    }

    return (
        <fieldset className={styles.range}>
            <legend>{label}</legend>
            <label className={styles.input}>От
                <Input name="min" value={min} onChange={change} />
            </label>
            <label className={styles.input}>До
                <Input name="max" value={max} onChange={change} />
            </label>
        </fieldset>
    )
}
