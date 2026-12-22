import React from "react"
import Button from '../../Button'
import styles from './CardNavigation.module.css'

export default function CardNavigation({ page, onChange, sections }) {
    const pages = { general: 'Общие сведения', ...sections }
    const entries = Object.entries(pages)
    const items = entries.map(([key, value]) => {
        const label = value.label ?? value
        const current = page === key ? 'page' : undefined
        const select = () => onChange(key)
        const nested = value.nested ? styles.nested : undefined
        const description = value.description
        return { key, label, current, select, nested, description }
    })

    return (
        <nav className={styles.root} aria-label="Разделы карточки">
            {items.map(item => (
                <Button
                    key={item.key}
                    className={item.nested}
                    aria-description={item.description}
                    onClick={item.select}
                    aria-current={item.current}>
                    {item.label}
                </Button>
            ))}
        </nav>
    )
}
