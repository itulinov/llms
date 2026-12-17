import React from 'react'
import Button from '../../Button'

import styles from './NavigationRail.module.css'
export default function NavigationRail({ model, user, onLogout }) {
    const { sections, section, setSection, showService } = model
    return (
        <nav className={styles.root} aria-label="Разделы LMS">
            {sections.map(([id, icon, title]) => (
                <Button
                    key={id}
                    className={section === id ? styles.active : undefined}
                    aria-label={title}
                    title={title}
                    aria-current={section === id ? 'page' : undefined}
                    onClick={() => setSection(id)}>
                    <span aria-hidden="true">
                        {id === 'structure' ? <PersonnelIcon /> : icon}
                    </span>
                </Button>
            ))}
            <div className={styles.user}>
                <span title={user.login} aria-label={user.login}>
                    ●
                </span>
                <Button
                    aria-label="Состояние API"
                    title="Состояние API"
                    onClick={showService}>
                    ⚙
                </Button>
                <Button aria-label="Выйти" onClick={onLogout} title="Выйти">
                    ⇥
                </Button>
            </div>
        </nav>
    )
}

function PersonnelIcon() {
    return (
        <svg width="22" height="22" viewBox="0 0 24 24" fill="none"
            stroke="currentColor" strokeWidth="1.25" strokeLinejoin="round">
            <circle cx="12" cy="4.5" r="2.5" />
            <circle cx="4.5" cy="6" r="2" />
            <circle cx="19.5" cy="6" r="2" />
            <path d="M8 16V9h8v7h-1.5v6h-5v-6z" />
            <path d="M8 10H2v6h1.5v5H8m8-11h6v6h-1.5v5H16" />
        </svg>
    )
}
