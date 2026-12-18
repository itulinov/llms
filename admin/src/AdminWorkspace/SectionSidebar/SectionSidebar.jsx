import React from 'react'
import Button from '../../Button'

import styles from './SectionSidebar.module.css'
export default function SectionSidebar({ model }) {
    const { section, sections, entities, entity, setEntity } = model
    const ids = Object.keys(entities)
    return (
        <aside className={styles.root}>
            <h2 className={styles.heading}>
                {sections.find(([id]) => id === section)?.[2]}
            </h2>
            {section === 'structure' ? (
                <nav aria-label="Меню персонала">
                    {[ids.slice(0, 2), ids.slice(2)].map(group => (
                        <div className={styles.group} key={group[0]}>
                            {group.map(id => (
                                <Button
                                    key={id}
                                    className={entity === id ? styles.active : undefined}
                                    aria-current={entity === id ? 'page' : undefined}
                                    onClick={() => setEntity(id)}>
                                    {entities[id]}
                                </Button>
                            ))}
                        </div>
                    ))}
                </nav>
            ) : (
                <p>Раздел находится в разработке.</p>
            )}
        </aside>
    )
}
