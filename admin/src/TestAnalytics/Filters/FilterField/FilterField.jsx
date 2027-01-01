import React from "react"
import Button from '../../../Button'
import Input from '../../../Input'
import Choice from '../Choice'
import Multiple from './Multiple'
import { changeFilter, getOptionsQuery, getValueByField } from '../helpers'
import styles from './FilterField.module.css'

export default function FilterField({ field, analytics }) {
    const { name, label, title, value } = field
    const { edit, draft, searchOptions } = analytics

    function update(key, input) {
        const next = getValueByField(field, input)
        const patch = changeFilter(draft, key, next)
        edit(patch)
    }

    function open() {
        const query = getOptionsQuery(draft, name, '')
        searchOptions({ ...query, name })
    }

    if (field.report) {
        const text = title || 'Выбрать'
        const action = 'Выбрать · ' + label
        return (
            <div className={styles.lookup}>
                {label}
                <Button type="button" aria-label={action} title={title}
                    aria-haspopup="dialog" onClick={open}>{text}</Button>
            </div>
        )
    }

    if (field.multiple) {
        return <Multiple field={field} update={update} />
    }

    if (field.labels) {
        return <Choice field={field} update={update} />
    }

    const change = event => update(name, event.target.value)
    const id = value[0] ?? ''
    return (
        <label className={styles.operation}>
            {label}
            <Input name={name} value={id} onChange={change} />
        </label>
    )
}
