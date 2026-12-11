import React from 'react'
import styles from './ColumnHeading.module.css'

export default function ColumnHeading({ label }) {
    return (
        <th className={styles.root} scope="col">
            {label}
        </th>
    )
}
