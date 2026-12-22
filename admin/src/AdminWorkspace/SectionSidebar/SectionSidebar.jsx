import React from "react"
import MenuGroup from './MenuGroup'
import styles from './SectionSidebar.module.css'

export default function SectionSidebar({ model }) {
    const { section, sectionTitle, entities, entity, setEntity } = model
    const ids = Object.keys(entities)
    const personnel = section === 'structure'
    const label = personnel ? 'Меню персонала' : 'Меню тестирования'
    const groups = personnel ? [ids.slice(0, 2), ids.slice(2)] : [ids]
    const menu = entity ? (
        <nav aria-label={label}>
            {groups.map(group => (
                <MenuGroup
                    key={group[0]}
                    ids={group}
                    entities={entities}
                    entity={entity}
                    setEntity={setEntity}
                />
            ))}
        </nav>
    ) : (
        <p>Раздел находится в разработке.</p>
    )

    return (
        <aside className={styles.root}>
            <h2 className={styles.heading}>{sectionTitle}</h2>
            {menu}
        </aside>
    )
}
