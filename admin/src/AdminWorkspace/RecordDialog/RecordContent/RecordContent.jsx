import React from 'react'
import styles from './RecordContent.module.css'
import AccountCard from '../../../AccountCard'
import Employees from '../../../Employees'
import Structure from '../../../Structure'

export default function RecordContent({ editor, service, currentUserId, ...callbacks }) {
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
        return <AccountCard currentUserId={currentUserId} login={editor.id} {...callbacks} />
    }
    if (editor.entity === 'collaborators') {
        return <Employees currentUserId={currentUserId} embedded initialId={editor.id} {...callbacks} />
    }
    return (
        <Structure
            embedded
            initialType={editor.entity}
            initialId={editor.id}
            {...callbacks}
        />
    )
}
