import React from "react"
import RecordCard from '../RecordCard'
import CardHeader from '../RecordCard/CardHeader'
import CardMessage from '../RecordCard/CardMessage'
import GeneralFields from './GeneralFields'
import QuestionAnswers from './QuestionAnswers'
import ConfirmationDialog from '../RecordCard/ConfirmationDialog'
import QuestionSettings from './QuestionSettings'
import QuestionUsage from './QuestionUsage'
import { useQuestion } from './useQuestion'
import styles from './QuestionCard.module.css'

export default function QuestionCard(props) {
    const { onClose, onOpenRelated, closePrompt } = props
    const model = useQuestion(props)
    const { saved, card, update, error, page, setPage, save, form } = model
    const formId = React.useId()
    if (!saved) {
        return (
            <CardHeader title="Вопрос" onClose={onClose}>
                <CardMessage error={error} status="Загрузка карточки…" />
            </CardHeader>
        )
    }

    const title = saved.id ? saved.title + ' — Вопрос' : 'Новый вопрос'
    const sections = {
        additional: 'Дополнительно',
        usage: 'Используется в тестах'
    }
    const hideGeneral = page !== 'general'
    const hideAdditional = page !== 'additional'
    const usage = page === 'usage' && (
        <QuestionUsage record={saved} onOpenRelated={onOpenRelated}
            onCount={model.updateTestsCount}
            onUnauthorized={props.onUnauthorized} />
    )

    return (
        <RecordCard title={title} record={saved} onClose={onClose}
            onOpenRelated={onOpenRelated} closePrompt={closePrompt}
            sections={sections} page={page} onChange={setPage}
            save={save} busy={model.busy} dirty={model.dirty}
            formId={formId} sharedForm showSave>
            <CardMessage id={model.errorId} error={error} status={model.notice} />
            <form className={styles.form} ref={form} id={formId} onSubmit={save}
                onInvalidCapture={model.showInvalidField}>
                <div hidden={hideGeneral} data-page="general">
                    <GeneralFields card={card} update={update} />
                    <QuestionAnswers card={card} updateData={model.updateData} />
                </div>
                <div hidden={hideAdditional} data-page="additional">
                    <QuestionSettings card={card} updateData={model.updateData} />
                </div>
            </form>
            {usage}
            <ConfirmationDialog prompt={model.prompt} />
        </RecordCard>
    )
}
