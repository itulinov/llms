import React from "react"
import Button from '../../Button'
import RecordCard from '../../RecordCard'
import CardHeader from '../../RecordCard/CardHeader'
import CardMessage from '../../RecordCard/CardMessage'
import ConfirmationDialog from '../../RecordCard/ConfirmationDialog'
import { useTest } from '../useTest'
import GeneralFields from './GeneralFields'
import { getTestPages } from './helpers'
import styles from './TestCard.module.css'

export default function TestCard(props) {
    const { onClose, onOpenRelated, closePrompt } = props
    const model = useTest(props)
    const { saved, card, update, error, page, setPage, save, busy } = model
    const formId = React.useId()
    if (!saved) {
        return (
            <CardHeader title="Тест" onClose={onClose}>
                <CardMessage error={error} status="Загрузка карточки…" />
            </CardHeader>
        )
    }

    const title = saved.id ? saved.name + ' — Тест' : 'Новый тест'
    const sections = getTestPages(card)
    const hideGeneral = page !== 'general'
    const entries = Object.entries(sections)
    const panels = entries.map(([id, item]) => {
        const hidden = page !== id
        return (
            <h2 key={id} hidden={hidden} data-page={id} tabIndex={-1}>
                {item.label}
            </h2>
        )
    })
    const actions = (
        <Button type="button" disabled={busy} onClick={model.addSection}>
            + Новый раздел
        </Button>
    )

    return (
        <RecordCard title={title} record={saved} onClose={onClose}
            onOpenRelated={onOpenRelated} closePrompt={closePrompt}
            sections={sections} page={page} onChange={setPage}
            save={save} busy={busy} dirty={model.dirty} extraActions={actions}
            formId={formId} sharedForm showSave>
            <CardMessage id={model.errorId} error={error} status={model.notice} />
            <form className={styles.form} ref={model.form} id={formId}
                onSubmit={save} onInvalidCapture={model.showInvalidField}>
                <div hidden={hideGeneral} data-page="general">
                    <GeneralFields card={card} saved={saved} update={update} />
                </div>
                {panels}
            </form>
            <ConfirmationDialog prompt={model.prompt} />
        </RecordCard>
    )
}
