import React from 'react'
import ColumnHeading from './ColumnHeading'
import RecordRow from './RecordRow'
import styles from './RecordTable.module.css'

export default function RecordTable({ model }) {
    const { entities, entity, columns, result, selected, setSelected, open } =
        model
    const employees = entity === 'collaborators'
    const className = employees
        ? styles.root + ' ' + styles.employees
        : styles.root
    const title = entities[entity]
    const visibleColumns = columns[entity]
    return (
        <div className={className} tabIndex="0" aria-label={title}>
            <table>
                <thead>
                    <tr>
                        {visibleColumns.map(([field, label]) => (
                            <ColumnHeading key={field} label={label} />
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {result.items.map((row) => (
                        <RecordRow
                            key={row.id}
                            row={row}
                            dismissed={employees && row.is_dismiss}
                            columns={visibleColumns}
                            selectedId={selected}
                            onSelect={setSelected}
                            onOpen={open}
                        />
                    ))}
                </tbody>
            </table>
        </div>
    )
}
