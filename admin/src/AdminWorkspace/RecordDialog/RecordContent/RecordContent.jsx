import React from "react"
import styles from './RecordContent.module.css'
import AccountCard from '../../../AccountCard'
import Employees from '../../../Employees'
import QuestionCard from '../../../Questions'
import Structure from '../../../Structure'
import TestCard from '../../../Tests'
import BulkAssignment from '../../../TestAssignments/BulkAssignment'
import AssignmentCard from '../../../TestAssignments/AssignmentCard'

export default function RecordContent(props) {
    const { editor, service, currentUserId, ...callbacks } = props
    if (!editor) {
        return null
    }
    if (editor.entity === 'service') {
        return (
            <p className={styles.root} role="status">
                {service}
            </p>
        )
    }
    if (editor.entity === 'accounts') {
        return (
            <AccountCard currentUserId={currentUserId}
                login={editor.id}
                {...callbacks}
            />
        )
    }
    if (editor.entity === 'collaborators') {
        return (
            <Employees embedded currentUserId={currentUserId}
                initialId={editor.id} {...callbacks} />
        )
    }
    if (editor.entity === 'questions') {
        return (
            <QuestionCard key={editor.id} initialId={editor.id} {...callbacks} />
        )
    }
    if (editor.entity === 'tests') {
        return (
            <TestCard key={editor.id} initialId={editor.id} {...callbacks} />
        )
    }
    if (editor.entity === 'test-assignments') {
        if (editor.bulk) {
            return <BulkAssignment {...callbacks} />
        }
        return (
            <AssignmentCard key={editor.id}
                initialId={editor.id} {...callbacks} />
        )
    }
    return (
        <Structure embedded initialType={editor.entity}
            initialId={editor.id} {...callbacks} />
    )
}
