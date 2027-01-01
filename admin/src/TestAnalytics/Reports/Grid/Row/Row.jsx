import React from "react"
import Button from '../../../../Button'
import { handleRowKey } from '../../helpers'
import styles from './Row.module.css'

export default function Row({ row, actions }) {
    const { selected, selectRow, open } = actions
    const { key, cells, label, note } = row
    const current = selected === key
    const choose = () => selectRow(key)
    const expand = () => open(key)
    const press = event => handleRowKey(event, expand)
    const name = 'Подробнее · ' + label
    const values = cells.map(cell => (
        <td key={cell.id} colSpan={cell.span}>
            {cell.value}
            <small>{cell.ratio}</small>
        </td>
    ))

    return (
        <tr className={styles.row} aria-current={current}
            tabIndex="0" onClick={choose} onDoubleClick={expand}
            onKeyDown={press}>
            <th scope="row">
                {label}
                <small>{note}</small>
                <Button type="button" aria-label={name} aria-haspopup="dialog"
                    onClick={expand}>Подробнее</Button>
            </th>
            {values}
        </tr>
    )
}
