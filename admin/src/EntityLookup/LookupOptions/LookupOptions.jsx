import React from 'react'
import ListEnd from '../../ListEnd'
import styles from './LookupOptions.module.css'

export default function LookupOptions({ id, label, value, onChange, data, selected, employee = false }) {
    function option(key, text) {
        return (
            <label key={key}>
                <input type="radio" name={id} value={key}
                    checked={(value || '') === key}
                    onChange={() => onChange(key || null)} />
                {text}
            </label>
        )
    }

    return (
        <div className={styles.root} data-list-scroll role="radiogroup" aria-label={label}>
            {option('', 'Не выбрано')}
            {value && !data.items.some(x => x.id === value) &&
                option(value, selected?.id === value
                    ? selected.name || selected.fullname
                    : 'Текущее значение')}
            {data.items.map(x => option(x.id, employee && x.code
                ? x.fullname + ' · ' + x.code
                : x.name || x.fullname))}
            <ListEnd list={data} />
        </div>
    )
}
