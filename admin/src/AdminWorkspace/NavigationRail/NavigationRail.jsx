import React from 'react'
import Button from '../../Button'

import styles from './NavigationRail.module.css'
export default function NavigationRail({ model, user, onLogout }) {
    const { sections, section, setSection, showService } = model
    return (
        <nav className={styles.root} aria-label="Разделы LMS">
            <div className={styles.brand}>LMS</div>
            {sections.map(([id, icon, title]) => (
                <Button
                    key={id}
                    className={section === id ? styles.active : undefined}
                    aria-label={title}
                    title={title}
                    aria-current={section === id ? 'page' : undefined}
                    onClick={() => setSection(id)}>
                    <span aria-hidden="true">{icon}</span>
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
