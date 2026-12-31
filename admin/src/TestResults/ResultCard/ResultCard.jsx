import React from "react"
import RecordCard from '../../RecordCard'
import CardMessage from '../../RecordCard/CardMessage'
import { useTestResult } from '../useTestResult'
import Actions from './Actions'
import Attempts from './Attempts'
import General from './General'
import History from './History'
import Invalidation from './Invalidation'
import Recovery from './Invalidation/Recovery'
import Protocol from './Protocol'
import Sections from './Sections'
import { getCardSections, getRequestByPage, getResultStatus } from './helpers'
import styles from './ResultCard.module.css'

export default function ResultCard(props) {
    const { onClose, onOpenRelated, onUnauthorized, closePrompt } = props
    const model = useTestResult(props)
    const { saved, busy, page, setPage, form } = model
    const title = saved
        ? saved.test_name + ' — ' + saved.collaborator_fullname
        : 'Результат тестирования'
    if (model.interrupted) {
        return (
            <Recovery title={title} model={model} onClose={onClose}
                closePrompt={closePrompt} />
        )
    }
    const sections = getCardSections()
    const request = getRequestByPage(model)
    const { data, status, error } = request
    const message = data ? getResultStatus(saved) : status
    const actions = <Actions model={model} request={request} />
    const panels = {
        general: General,
        attempts: Attempts,
        sections: Sections,
        protocol: Protocol,
        history: History
    }
    const Panel = panels[page]
    const shared = { ...model, onUnauthorized }
    const ready = data || request.keepPanel
    const content = ready && <Panel model={shared} onOpen={onOpenRelated} />

    return (
        <RecordCard title={title} onClose={onClose} extraActions={actions}
            page={page} sections={sections} onChange={setPage}
            busy={busy} showSave={false}>
            <CardMessage error={error} status={message} />
            <div ref={form} className={styles.card} data-page={page}>
                {content}
                <Invalidation model={model} />
            </div>
        </RecordCard>
    )
}
