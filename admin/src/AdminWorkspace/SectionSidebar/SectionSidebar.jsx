import React from 'react'
import Button from '../../Button'

import styles from './SectionSidebar.module.css'
export default function SectionSidebar({ model }) {
    const { section, sections, entities, entity, setEntity } = model
    return (
        <aside className={styles.root}>
            <h2 className={styles.heading}>
                {sections.find(([id]) => id === section)?.[2]}
            </h2>
            {section === 'structure' ? (
                <nav aria-label="Меню персонала">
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
