import React, { useId, useState } from 'react'
import Button from '../../Button'
import RecordCard from '../../RecordCard'
import CardMessage from '../../RecordCard/CardMessage'
import CardActions from '../../RecordCard/CardActions'
import TransferDialog from '../Transfer/TransferDialog'
import TransferHistory from '../Transfer/TransferHistory'
import CardHeader from '../../RecordCard/CardHeader'
import StructureForm from '../StructureForm'
import PositionAssignment from '../PositionAssignment'
import { configs } from '../helpers'
import styles from './StructureEditor.module.css'

export default function StructureEditor({ model, initialType, onClose, closePrompt }) {
    const { editor, busy, error, reload } = model
    const formId = useId()
    const [page, setPage] = useState('general')
    const [moving, setMoving] = useState(false)
    if (!editor) {
        if (!initialType) return null
        return (
            <CardHeader title={configs[initialType].title} onClose={onClose}>
                <CardMessage error={error} status="Загрузка карточки…" />
            </CardHeader>
        )
    }

    const { type, value } = editor
    const { title, newTitle } = configs[type]
    const assignment = type === 'positions' && value.id
    const subdivision = type === 'subdivisions' && value.id

    async function openTransfer() {
        if (model.dirty) {
            if (!window.confirm('Перед переносом нужно сохранить изменения. Сохранить?')) return
            setPage('general')
            if (!await model.save()) return
        }
        setMoving(true)
    }

    const form = <StructureForm model={model} formId={formId} />
    const refresh = value.id && (
        <Button className={styles.reload} disabled={busy} onClick={reload}>
            Загрузить актуальную карточку
        </Button>
    )
    if (!initialType) {
        return (
            <>
                <h2>{title}</h2>
                {form}
                <Button form={formId} type="submit" disabled={busy}>Сохранить</Button>
                {refresh}
                {assignment && <PositionAssignment model={model} />}
            </>
        )
    }

    return (
        <RecordCard
            record={value}
            onOpenRelated={model.onOpenRelated}
            title={value.id ? value.name + ' — ' + title : newTitle}
            onClose={onClose}
            closePrompt={closePrompt}
            save={model.save}
            dirty={model.dirty}
            formId={formId}
            busy={busy}
            extraActions={subdivision && (
                <CardActions disabled={busy} onSelect={openTransfer}>Перенести в другую организацию</CardActions>
            )}
            sections={assignment ? { assignment: 'Закрепление сотрудника' }
                : subdivision ? { history: 'История переносов' } : undefined}
            page={page}
            onChange={setPage}>
            <CardMessage error={model.hints ? 'Проверьте поля.' : error} status={busy && 'Загрузка…'} />
            {error && refresh}
            {page === 'general' && form}
            {page === 'assignment' && <PositionAssignment model={model} />}
            {page === 'history' && <TransferHistory card={value} onUnauthorized={model.onUnauthorized} />}
            {moving && <TransferDialog card={value} onUnauthorized={model.onUnauthorized}
                onClose={() => setMoving(false)}
                onTransferred={saved => {
                    model.transferred(saved)
                    setMoving(false)
                    setPage('general')
                }} />}
        </RecordCard>
    )
}
