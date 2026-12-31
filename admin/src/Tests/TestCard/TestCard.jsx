import React from "react"
import RecordCard from '../../RecordCard'
import CardHeader from '../../RecordCard/CardHeader'
import CardMessage from '../../RecordCard/CardMessage'
import ConfirmationDialog from '../../RecordCard/ConfirmationDialog'
import { useTest } from '../useTest'
import TestActions from './TestActions'
import TestPanels from './TestPanels'
import Preview from './Preview'
import QuestionPicker from './TestStructure/QuestionPicker'
import { getTestPages } from './helpers'
import styles from './TestCard.module.css'

export default function TestCard(props) {
    const { onClose, onOpenRelated, closePrompt } = props
    const model = useTest(props)
    const { saved, card, error, page, setPage, save, busy } = model
    const formId = React.useId()
    if (!saved) {
        return (
            <CardHeader title="Тест" onClose={onClose}>
                <CardMessage error={error} status="Загрузка карточки…" />
            </CardHeader>
        )
    }

    const title = saved.id ? saved.name + ' — Тест' : 'Новый тест'
    const checkQuestions = saved.questions_count > 0
    const sections = getTestPages(card, saved.id)
    const notice = model.notice && (
        <div className={styles.notice}>{model.notice}</div>
    )
    const picker = model.picker && (
        <QuestionPicker {...model.picker} sections={card.sections} />
    )
    const actions = <TestActions model={model} />
    const preview = model.preview && <Preview session={model.preview} />

    const editor = (
        <RecordCard title={title} record={saved} onClose={onClose}
            onOpenRelated={onOpenRelated} closePrompt={closePrompt}
            sections={sections} page={page} onChange={setPage}
            save={save} busy={busy} dirty={model.dirty} extraActions={actions}
            formId={formId} sharedForm showSave saveUnchanged={checkQuestions}>
            <CardMessage id={model.errorId} error={error} status={notice} />
            <form className={styles.form} ref={model.form} id={formId}
                onSubmit={save} onInvalidCapture={model.showInvalidField}>
                <TestPanels model={model} sections={sections} />
            </form>
            {picker}
            <ConfirmationDialog prompt={model.prompt} />
        </RecordCard>
    )
    return (
        <>
            {editor}
            {preview}
        </>
    )
}
