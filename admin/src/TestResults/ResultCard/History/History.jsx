import React from "react"
import Button from '../../../Button'
import {
    default as AssignmentHistory
} from '../../../TestAssignments/AssignmentCard/AssignmentHistory'
import styles from './History.module.css'

export default function History({ model, onOpen }) {
    function open(event) {
        onOpen('test-assignments', model.saved.id, event.currentTarget)
    }

    return (
        <div className={styles.history}>
            <div className={styles.heading}>
                <h2>История назначения</h2>
                <Button type="button" onClick={open}>Открыть назначение</Button>
            </div>
            <AssignmentHistory model={model} onOpen={onOpen} />
        </div>
    )
}
