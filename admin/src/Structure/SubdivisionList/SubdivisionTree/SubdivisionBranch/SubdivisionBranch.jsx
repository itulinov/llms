import React from 'react'
import Button from '../../../../Button'
import styles from './SubdivisionBranch.module.css'
import SubdivisionTree from '../SubdivisionTree.jsx'

export default function SubdivisionBranch({
    item,
    subdivisions,
    onSelect,
    ancestors
}) {
    const branch = [...ancestors, item.id]
    function select() {
        onSelect(item)
    }
    return (
        <li className={styles.root}>
            <Button onClick={select}>{item.name}</Button>
            <SubdivisionTree
                subdivisions={subdivisions}
                onSelect={onSelect}
                parent={item.id}
                ancestors={branch}
            />
        </li>
    )
}
