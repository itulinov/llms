import React from 'react'
import Button from '../../Button'
import styles from './CardNavigation.module.css'

export default function CardNavigation({ page, onChange, sections }) {
    const pages = { general: 'Общие сведения', ...sections }
    return (
        <nav className={styles.root} aria-label="Разделы карточки">
            {Object.entries(pages).map(([key, label]) => (
                <Button
                    key={key}
                    onClick={() => onChange(key)}
                    aria-current={page === key ? 'page' : undefined}>
                    {label}
                </Button>
            ))}
        </nav>
    )
}
