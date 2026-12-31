import React from "react"
import Button from '../../../Button'
import styles from './SelectedRecipients.module.css'

export default function SelectedRecipients({ model, field, label }) {
    const selected = model.card[field]
    if (!selected.length) {
        return null
    }
    const hideLabel = !label
    const items = selected.map(item => {
        const remove = () => {
            const next = selected.filter(value => value.id !== item.id)
            model.update(field, next)
        }
        const action = label ? 'Вернуть ' : 'Убрать '
        const name = action + item.label
        return (
            <Button key={item.id} type="button" onClick={remove}
                title={name} aria-label={name}>
                {item.label} ×
            </Button>
        )
    })
    return (
        <div className={styles.selected}>
            <strong hidden={hideLabel}>{label}</strong>
            {items}
        </div>
    )
}
