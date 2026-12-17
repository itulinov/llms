import React from 'react'
import Input from '../../../Input'
import Select from '../../../Select'
import CardField from '../../../RecordCard/CardField'
import styles from './StructureField.module.css'

export default function StructureField({ name, label, card, onChange }) {
    function update(key, value) {
        onChange({ [key]: value })
    }

    if (name.startsWith('is_')) {
        return (
            <label className={styles.flag}>
                <Input
                    type="checkbox"
                    checked={Boolean(card[name])}
                    onChange={event => update(name, event.target.checked)}
                />
                {label}
            </label>
        )
    }
    if (name === 'status') {
        return (
            <label className={styles.status}>
                {label}
                <Select value={card.status || 'active'} onChange={e => update(name, e.target.value)}>
                    <option value="active">Действует</option>
                    <option value="plan">План</option>
                    <option value="project">Проект</option>
                    <option value="close">Закрыто</option>
                    <option value="cancel">Отменено</option>
                </Select>
            </label>
        )
    }
    return (
        <CardField
            card={card}
            name={name}
            label={label}
            update={update}
            required={name === 'name'}
            wide={name === 'name' || name === 'disp_name'}
            type={name.endsWith('_date') ? 'date' : 'text'}
        />
    )
}
