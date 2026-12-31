import React from "react"
import Button from '../../Button'
import RecordCard from '../../RecordCard'
import CardMessage from '../../RecordCard/CardMessage'
import {
    default as AssignmentHistory
} from '../../TestAssignments/AssignmentCard/AssignmentHistory'
import { useTestResult } from '../useTestResult'
import Attempts from './Attempts'
import General from './General'
import Protocol from './Protocol'
import Sections from './Sections'
import { getCardSections, getRequestByPage, getResultStatus } from './helpers'
import styles from './ResultCard.module.css'

export default function ResultCard(props) {
    const { onClose, onOpenRelated, onUnauthorized } = props
    const model = useTestResult(props)
    const { saved, busy, page, setPage, form, errorId } = model
    const title = saved
        ? saved.test_name + ' — ' + saved.collaborator_fullname
        : 'Результат тестирования'
    const sections = getCardSections()
    const request = getRequestByPage(model)
    const { data, status, error, retry } = request
    const message = data ? getResultStatus(saved) : status
    const actions = error && <Button onClick={retry}>Повторить</Button>
    const panels = {
        general: General,
        attempts: Attempts,
        sections: Sections,
        protocol: Protocol,
        history: AssignmentHistory
    }
    const Panel = panels[page]
    const shared = { ...model, onUnauthorized }
    const ready = data || request.keepPanel
    const content = ready && <Panel model={shared} onOpen={onOpenRelated} />

    return (
        <RecordCard title={title} onClose={onClose} extraActions={actions}
            page={page} sections={sections} onChange={setPage}
            busy={busy} showSave={false}>
            <CardMessage error={error} status={message} id={errorId} />
            <div ref={form} className={styles.card} data-page={page}>
                {content}
            </div>
        </RecordCard>
    )
}
