import React from "react"
import Button from '../../../../Button'
import RecordFields from '../../../../TestAssignments/AssignmentCard/RecordFields'
import { getSectionFields, getSectionTitle } from '../helpers'
import styles from './Section.module.css'

export default function Section({ row, sectionId, onOpen }) {
    const title = getSectionTitle(row)
    const fields = getSectionFields(row)
    const current = row.section_id.toLowerCase() === sectionId
    const open = () => onOpen(row.section_id)
    const section = React.useRef(null)

    React.useLayoutEffect(() => {
        if (current) {
            section.current.scrollIntoView({ block: 'nearest' })
        }
    }, [current])

    return (
        <article ref={section} className={styles.section} aria-current={current}
            aria-label={title}>
            <h3>{title}</h3>
            <RecordFields fields={fields} />
            <Button onClick={open}>К протоколу раздела</Button>
        </article>
    )
}
