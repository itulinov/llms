import React from "react"
import ListEnd from '../../ListEnd'
import ColumnHeading from './ColumnHeading'
import RecordRow from './RecordRow'
import styles from './RecordTable.module.css'

export default function RecordTable({ model }) {
    const { entities, entity, columns, result, scroll, state } = model
    const { selected, setSelected, open } = model
    const container = React.useRef(null)
    React.useLayoutEffect(() => {
        container.current.scrollTop = scroll.current[entity] || 0
    }, [entity, state.q, scroll])

    function rememberScroll(event) {
        scroll.current[entity] = event.currentTarget.scrollTop
    }

    const tableClass = styles[entity]
    const title = entities[entity]
    const visibleColumns = columns[entity]

    return (
        <div ref={container} data-list-scroll onScroll={rememberScroll}
            className={styles.root} tabIndex="0" aria-label={title}>
            <table className={tableClass}>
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
                            entity={entity}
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
