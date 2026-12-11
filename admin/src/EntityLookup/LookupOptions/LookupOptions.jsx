import React from 'react'
import Select from '../../Select'
import styles from './LookupOptions.module.css'

export default function LookupOptions({ id, value, onChange, data, selected }) {
    return (
        <Select
            className={styles.root}
            id={id}
            value={value || ''}
            onChange={(e) => onChange(e.target.value || null)}>
            <option value="">Не выбрано</option>
            {value && !data.items.some((x) => x.id === value) && (
                <option value={value}>
                    {selected?.id === value
                        ? selected.name || selected.fullname
                        : 'Текущее значение'}
                </option>
            )}
            {data.items.map((x) => (
                <option key={x.id} value={x.id}>
                    {x.name || x.fullname}
                </option>
            ))}
        </Select>
    )
}
