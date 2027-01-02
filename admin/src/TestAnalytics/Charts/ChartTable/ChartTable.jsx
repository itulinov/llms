import React from "react"
import Button from '../../../Button'
import styles from './ChartTable.module.css'

export default function ChartTable({ chart, select }) {
    const { title, rows } = chart
    const items = rows.map(row => {
        const choose = () => select(row)
        const disabled = !row.query
        const name = chart.legend ? row.name + ' · ' + row.label : row.label
        return (
            <tr key={row.key}>
                <th scope="row">
                    <Button type="button" disabled={disabled} aria-label={name}
                        onClick={choose}>{row.label}</Button>
                </th>
                <td><strong>{row.value}</strong><br />{row.name}</td>
                <td>{row.description}</td>
            </tr>
        )
    })

    return (
        <div className={styles.root}>
            <table aria-label={title}>
                <thead>
                    <tr>
                        <th scope="col">Группа или период</th>
                        <th scope="col">Значение</th>
                        <th scope="col">Сведения</th>
                    </tr>
                </thead>
                <tbody>{items}</tbody>
            </table>
        </div>
    )
}
