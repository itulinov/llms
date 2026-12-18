import React from 'react'
import NavigationRail from './NavigationRail'
import SectionSidebar from './SectionSidebar'
import WorkspaceContent from './WorkspaceContent'
import RecordDialog from './RecordDialog'
import { useAdminWorkspace } from './useAdminWorkspace'
import styles from './AdminWorkspace.module.css'

export default function AdminWorkspace(props) {
    const { user, onLogout, onUnauthorized, authError } = props
    const model = useAdminWorkspace(props)

    return (
        <div className={styles.root}>
            <NavigationRail model={model} user={user} onLogout={onLogout} />
            <SectionSidebar model={model} />
            <WorkspaceContent
                model={model}
                authError={authError}
                onUnauthorized={onUnauthorized}
            />
            <RecordDialog currentUserId={user.id} model={model} onUnauthorized={onUnauthorized} />
        </div>
    )
}
