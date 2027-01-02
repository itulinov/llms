import React from "react"
import styles from './RecordContent.module.css'
import AccountCard from '../../../AccountCard'
import Employees from '../../../Employees'
import QuestionCard from '../../../Questions'
import Structure from '../../../Structure'
import TestCard from '../../../Tests'
import BulkAssignment from '../../../TestAssignments/BulkAssignment'
import AssignmentCard from '../../../TestAssignments/AssignmentCard'
import ResultCard from '../../../TestResults/ResultCard'

export default function RecordContent(props) {
    const { editor, service, currentUserId, ...callbacks } = props
    if (!editor) {
        return null
    }
    const { entity, id } = editor
    if (entity === 'service') {
        return (
            <p className={styles.root} role="status">
                {service}
            </p>
        )
    }
    if (entity === 'accounts') {
        return (
            <AccountCard currentUserId={currentUserId} login={id}
                {...callbacks}
            />
        )
    }
    const card = { initialId: id, ...callbacks }
    if (entity === 'collaborators') {
        return (
            <Employees embedded currentUserId={currentUserId} {...card} />
        )
    }
    if (entity === 'questions') {
        return <QuestionCard key={id} {...card} />
    }
    if (entity === 'tests') {
        return <TestCard key={id} {...card} />
    }
    if (entity === 'test-assignments') {
        if (editor.bulk) {
            return <BulkAssignment {...callbacks} />
        }
        return <AssignmentCard key={id} {...card} />
    }
    if (entity === 'test-results') {
        return <ResultCard key={id} initialResult={editor.initialResult}
            {...card} />
    }
    return <Structure embedded initialType={entity} {...card} />
}
