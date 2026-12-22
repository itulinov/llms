import React from "react"
import Button from '../../Button'
import SectionIcon from './SectionIcon'
import styles from './NavigationRail.module.css'

export default function NavigationRail({ model, user, onLogout }) {
    const { sections, section, setSection, showService } = model
    const items = sections.map(([id, icon, title]) => {
        const active = section === id
        const className = active ? styles.active : undefined
        const current = active ? 'page' : undefined
        const select = () => setSection(id)
        return { id, icon, title, className, current, select }
    })

    return (
        <nav className={styles.root} aria-label="Разделы LMS">
            {items.map(item => (
                <Button
                    key={item.id}
                    className={item.className}
                    aria-label={item.title}
                    title={item.title}
                    aria-current={item.current}
                    onClick={item.select}>
                    <SectionIcon id={item.id} icon={item.icon} />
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
