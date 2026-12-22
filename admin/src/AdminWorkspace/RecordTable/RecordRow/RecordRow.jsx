import React from "react"
import styles from './RecordRow.module.css'
import RecordCell from './RecordCell'
import { getRowStateByEntity } from './helpers'

export default function RecordRow({
    row,
    entity,
    columns,
    selectedId,
    onSelect,
    onOpen
}) {
    const [[labelField]] = columns
    const label = row[labelField]
    const { description, dismissed } = getRowStateByEntity(entity, row)
    const className = dismissed
        ? styles.root + ' ' + styles.dismissed
        : styles.root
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
                <RecordCell
                    key={field}
                    entity={entity}
                    row={row}
                    field={field}
                    index={index}
                    description={description}
                />
            ))}
        </tr>
    )
}
