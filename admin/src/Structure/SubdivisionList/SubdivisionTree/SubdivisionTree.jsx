import React from 'react'
import styles from './SubdivisionTree.module.css'
import SubdivisionBranch from './SubdivisionBranch'

export default function SubdivisionTree({
    subdivisions,
    onSelect,
    parent = null,
    ancestors = []
}) {
    const children = subdivisions.filter(
        (item) => item.parent_id === parent && !ancestors.includes(item.id)
    )
    return (
        <ul className={styles.root}>
            {children.map((item) => (
                <SubdivisionBranch
                    key={item.id}
                    item={item}
                    subdivisions={subdivisions}
                    onSelect={onSelect}
                    ancestors={ancestors}
                />
            ))}
        </ul>
    )
}
