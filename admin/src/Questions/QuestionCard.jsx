import React from "react"
import RecordCard from '../RecordCard'
import CardHeader from '../RecordCard/CardHeader'
import CardMessage from '../RecordCard/CardMessage'
import GeneralFields from './GeneralFields'
import QuestionAnswers from './QuestionAnswers'
import QuestionDialog from './QuestionDialog'
import QuestionSettings from './QuestionSettings'
import { useQuestion } from './useQuestion'
import { getUsageMessage } from './helpers'
import styles from './QuestionCard.module.css'

export default function QuestionCard(props) {
    const { onClose, onOpenRelated, closePrompt } = props
    const model = useQuestion(props)
    const { saved, card, update, error, notice, page, setPage } = model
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
    const editable = page !== 'usage'
    const usage = getUsageMessage(saved)

    return (
        <RecordCard title={title} record={saved} onClose={onClose}
            onOpenRelated={onOpenRelated} closePrompt={closePrompt}
            sections={sections} page={page} onChange={setPage}
            save={model.save} busy={model.busy} dirty={model.dirty}
            formId={formId} sharedForm showSave={editable}>
            <CardMessage error={error} status={notice} />
            <form className={styles.form} id={formId} onSubmit={model.save}
                onInvalidCapture={model.showInvalidField}>
                <div hidden={hideGeneral}>
                    <GeneralFields card={card} update={update} />
                    <QuestionAnswers card={card} updateData={model.updateData} />
                </div>
                <div hidden={hideAdditional}>
                    <QuestionSettings card={card} updateData={model.updateData} />
                </div>
            </form>
            <p className={styles.usage} hidden={editable}>{usage}</p>
            <QuestionDialog change={model.typeChange}
                onConfirm={model.confirmTypeChange}
                onCancel={model.cancelTypeChange} />
        </RecordCard>
    )
}
