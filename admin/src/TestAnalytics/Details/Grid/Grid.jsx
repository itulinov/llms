import React from "react"
import Button from '../../../Button'
import { getDetailOrder, getDetailRow } from '../helpers'
import Record from './Record'
import styles from './Grid.module.css'

export default function Grid({ analytics }) {
    const { details, sortDetails, openRecord, openParticipant } = analytics
    const { data, query } = details
    const [selected, select] = React.useState(null)
    if (!data.items.length) {
        return null
    }

    const { next, aria, arrow } = getDetailOrder(query)
    const sort = () => sortDetails(next)
    const rows = data.items.map(item => getDetailRow(item, query))
    const actions = { selected, select, openRecord, openParticipant }
    const heading = rows[0].member ? 'Сотрудник' : 'Назначение'

    return (
        <div className={styles.grid}>
            <table aria-label="Детализация показателя">
                <thead>
                    <tr>
                        <th scope="col">{heading}</th>
                        <th scope="col" aria-sort={aria}>
                            <Button type="button" onClick={sort}>
                                Значение{arrow}
                            </Button>
                        </th>
                        <th scope="col">Открыть</th>
                    </tr>
                </thead>
                <tbody>
                    {rows.map(row => (
                        <Record key={row.key} row={row} actions={actions} />
                    ))}
                </tbody>
            </table>
        </div>
    )
}
