import React from 'react'
import Input from '../../../Input'
import Select from '../../../Select'
import styles from './StructureField.module.css'

export default function StructureField({ name, label, value, onChange }) {
    const checkbox = name.startsWith('is_')
    const date = name.endsWith('_date')
    const inputType = checkbox ? 'checkbox' : date ? 'date' : 'text'
    const inputValue = checkbox ? undefined : (value ?? '')
    const required = name === 'name'

    function change(event) {
        const nextValue = checkbox ? event.target.checked : event.target.value
        onChange({ [name]: nextValue })
    }

    const control =
        name === 'status' ? (
            <Select value={value || 'active'} onChange={change}>
                <option>active</option>
                <option>plan</option>
                <option>project</option>
                <option>close</option>
                <option>cancel</option>
            </Select>
        ) : (
            <Input
                type={inputType}
                checked={Boolean(value)}
                value={inputValue}
                required={required}
                onChange={change}
            />
        )
    return (
        <label className={styles.root}>
            {label}
            {control}
        </label>
    )
}
