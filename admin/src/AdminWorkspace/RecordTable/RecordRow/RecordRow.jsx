import React from 'react'
import styles from './RecordRow.module.css'
import RecordCell from './RecordCell'

export default function RecordRow({
    row,
    columns,
    selectedId,
    onSelect,
    onOpen
}) {
    const label = row.fullname || row.name
    const selected = row.id === selectedId
    function select() {
        onSelect(row.id)
    }
    function open(event) {
        onOpen(row.id, event)
    }
    function handleKeyDown(event) {
        if (event.key === 'Enter') {
            event.preventDefault()
            open(event)
        }
    }

    return (
        <tr
            className={styles.root}
            data-record-id={row.id}
            tabIndex="0"
            aria-label={label}
            aria-selected={selected}
            onClick={select}
            onDoubleClick={open}
            onKeyDown={handleKeyDown}>
            {columns.map(([field], index) => (
                <RecordCell key={field} field={field} index={index} row={row} />
            ))}
        </tr>
    )
}
