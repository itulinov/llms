import React from "react"
import styles from './RecordContent.module.css'
import AccountCard from '../../../AccountCard'
import Employees from '../../../Employees'
import QuestionCard from '../../../Questions'
import CardHeader from '../../../RecordCard/CardHeader'
import Structure from '../../../Structure'
import { configs } from '../../../Structure/helpers'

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
            <AccountCard
                currentUserId={currentUserId}
                login={editor.id}
                {...callbacks}
            />
        )
    }
    if (editor.entity === 'collaborators') {
        return (
            <Employees
                currentUserId={currentUserId}
                embedded
                initialId={editor.id}
                {...callbacks}
            />
        )
    }
    if (editor.entity === 'questions') {
        return (
            <QuestionCard key={editor.id} initialId={editor.id} {...callbacks} />
        )
    }
    if (!configs[editor.entity]) {
        return (
            <CardHeader
                title="Карточка находится в разработке"
                onClose={callbacks.onClose}
            />
        )
    }
    return (
        <Structure embedded initialType={editor.entity}
            initialId={editor.id} {...callbacks} />
    )
}
