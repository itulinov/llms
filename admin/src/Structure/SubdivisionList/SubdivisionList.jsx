import React from 'react'
import Button from '../../Button'
import styles from './SubdivisionList.module.css'
import SubdivisionTree from './SubdivisionTree'

export default function SubdivisionList({ model }) {
    const {
        org,
        leave,
        setOrg,
        setEditor,
        setDirty,
        edit,
        subs: subdivisions,
        selectSubdivision: onSelect
    } = model
    return (
        <section className={styles.root}>
            <h2 className={styles.heading}>{org.name}: подразделения</h2>
            <Button
                onClick={() => {
                    if (leave()) {
                        setOrg(null)
                        setEditor(null)
                        setDirty(false)
                    }
                }}>
                Назад к организациям
            </Button>
            <Button onClick={() => edit('subdivisions')}>
                Создать подразделение
            </Button>
            <SubdivisionTree subdivisions={subdivisions} onSelect={onSelect} />
        </section>
    )
}
