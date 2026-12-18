import React from 'react'
import ListEnd from '../../ListEnd'
import styles from './LookupOptions.module.css'

export default function LookupOptions({ id, label, value, onChange, data, selected, formatOption, employee = false }) {
    function display(item) {
        if (formatOption) return formatOption(item)
        return employee && item.code ? item.fullname + ' · ' + item.code : item.name || item.fullname
    }

    function option(key, text, item = null) {
        return (
            <label key={key}>
                <input type="radio" name={id} value={key}
                    checked={(value || '') === key}
                    onChange={() => onChange(key || null, item)} />
                {text}
            </label>
        )
    }

    return (
        <div className={styles.root} data-list-scroll role="radiogroup" aria-label={label}>
            {option('', 'Не выбрано')}
            {value && !data.items.some(x => x.id === value) &&
                option(value, selected?.id === value
                    ? display(selected)
                    : 'Текущее значение', selected)}
            {data.items.map(item => option(item.id, display(item), item))}
            <ListEnd list={data} inCard />
        </div>
    )
}
