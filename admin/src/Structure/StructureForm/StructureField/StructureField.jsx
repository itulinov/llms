import React from 'react'
import Input from '../../../Input'
import Select from '../../../Select'
import { statusLabels } from '../../helpers'
import CardField from '../../../RecordCard/CardField'
import styles from './StructureField.module.css'

export default function StructureField({ name, label, card, onChange, statuses, hint }) {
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
                    {(statuses || ['active', 'plan', 'project', 'close', 'cancel']).map(status => (
                        <option key={status} value={status}>{statusLabels[status]}</option>
                    ))}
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
            hint={hint}
            required={name === 'name'}
            wide={name === 'name' || name === 'disp_name'}
            type={name.endsWith('_date') ? 'date' : 'text'}
        />
    )
}
