import React from 'react'
import Button from '../../Button'

import styles from './SectionSidebar.module.css'
export default function SectionSidebar({ model }) {
    const { section, sections, entities, entity, setEntity } = model
    return (
        <aside className={styles.root}>
            <h2 className={styles.heading}>
                {section === 'structure'
                    ? 'Оргструктура'
                    : sections.find((s) => s[0] === section)?.[2]}
            </h2>
            {section === 'structure' ? (
                <nav aria-label="Меню оргструктуры">
                    {Object.entries(entities).map(([id, title]) => (
                        <Button
                            key={id}
                            className={entity === id ? styles.active : undefined}
                            aria-current={entity === id ? 'page' : undefined}
                            onClick={() => setEntity(id)}>
                            {title}
                        </Button>
                    ))}
                </nav>
            ) : (
                <p>Раздел находится в разработке.</p>
            )}
        </aside>
    )
}
