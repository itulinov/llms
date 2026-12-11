import React from 'react'
import Select from '../../../Select'
import styles from './SexField.module.css'

export default function SexField({ value, update }) {
    const selected = value ?? ''
    const legacy = selected && selected !== 'male' && selected !== 'female'
    const historical = legacy ? (
        <option value={selected}>{selected}</option>
    ) : null

    function change(event) {
        update('sex', event.target.value)
    }

    return (
        <label className={styles.root}>
            Пол
            <Select
                className={styles.select}
                aria-label="Пол"
                value={selected}
                onChange={change}>
                <option value="">Не указан</option>
                <option value="male">Мужской</option>
                <option value="female">Женский</option>
                {historical}
            </Select>
        </label>
    )
}
