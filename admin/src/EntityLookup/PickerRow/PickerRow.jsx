import React from "react"
import styles from './PickerRow.module.css'

export default function PickerRow({ option, columns }) {
    const { item, selected, tabIndex, select, apply } = option
    const cells = columns.map(([title, display]) => {
        const value = display(item)
        return <td key={title}>{value}</td>
    })

    return (
        <tr className={styles.row} aria-selected={selected} tabIndex={tabIndex}
            onFocus={select} onClick={select} onDoubleClick={apply}>
            {cells}
        </tr>
    )
}
