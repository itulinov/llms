import React from "react"
import Button from '../../../Button'
import Row from './Row'
import styles from './Grid.module.css'

export default function Grid({ analytics, table, open, sort }) {
    const { selected, selectRow } = analytics
    const { headers, rows, total } = table
    const actions = { selected, selectRow, open }
    const titles = headers.map(column => {
        const { next, label, id, aria, arrow } = column
        const order = () => sort(next)
        const title = next ? (
            <Button type="button" onClick={order}>
                {label}<span aria-hidden="true">{arrow}</span>
            </Button>
        ) : label
        return <th key={id} scope="col" aria-sort={aria}>{title}</th>
    })

    return (
        <div className={styles.grid} role="region" aria-label="Строки отчёта"
            tabIndex="0">
            <table aria-label="Показатели отчёта">
                <thead>
                    <tr>{titles}</tr>
                </thead>
                <tbody>
                    {rows.map(row => (
                        <Row key={row.key} row={row} actions={actions} />
                    ))}
                </tbody>
                <tfoot>
                    <Row row={total} actions={actions} />
                </tfoot>
            </table>
        </div>
    )
}
