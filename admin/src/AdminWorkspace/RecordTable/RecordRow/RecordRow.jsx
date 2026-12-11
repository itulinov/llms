import React from 'react'
import styles from './RecordRow.module.css'
import RecordCell from './RecordCell'

export default function RecordRow({
    row,
    dismissed,
    columns,
    selectedId,
    onSelect,
    onOpen
}) {
    const label = row.fullname || row.name
    const className = dismissed
        ? styles.root + ' ' + styles.dismissed
        : styles.root
    const description = dismissed ? 'Уволен' : undefined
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
            className={className}
            data-record-id={row.id}
            tabIndex="0"
            aria-label={label}
            aria-description={description}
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
