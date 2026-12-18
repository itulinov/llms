import ListEnd from '../../ListEnd'
import React, { useLayoutEffect, useRef } from 'react'
import ColumnHeading from './ColumnHeading'
import RecordRow from './RecordRow'
import styles from './RecordTable.module.css'

export default function RecordTable({ model }) {
    const { entities, entity, columns, result, selected, setSelected, open } =
        model
    const container = useRef(null)
    const { scroll, state } = model
    useLayoutEffect(() => {
        container.current.scrollTop = scroll.current[entity] || 0
    }, [entity, state.q, scroll])
    const employees = entity === 'collaborators'
    const title = entities[entity]
    const visibleColumns = columns[entity]
    return (
        <div ref={container} data-list-scroll
             onScroll={event => { scroll.current[entity] = event.currentTarget.scrollTop }}
             className={styles.root} tabIndex="0" aria-label={title}>
            <table className={entity === 'accounts' ? styles.accounts : undefined}>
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
                            label={entity === 'accounts' ? row.login : row.fullname || row.name}
                            dismissed={employees && row.is_dismiss}
                            columns={visibleColumns}
                            selectedId={selected}
                            onSelect={setSelected}
                            onOpen={open}
                        />
                    ))}
                </tbody>
            </table>
            <ListEnd list={result} />
        </div>
    )
}
