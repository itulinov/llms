import React, { useId, useState } from 'react'
import Button from '../../Button'
import RecordCard from '../../RecordCard'
import CardHeader from '../../RecordCard/CardHeader'
import StructureForm from '../StructureForm'
import PositionAssignment from '../PositionAssignment'
import { configs } from '../helpers'
import styles from './StructureEditor.module.css'

export default function StructureEditor({ model, initialType, onClose, closePrompt }) {
    const { editor, busy, error, reload } = model
    const formId = useId()
    const [page, setPage] = useState('general')
    if (!editor) {
        if (!initialType) return null
        return (
            <>
                <CardHeader title={configs[initialType].title} onClose={onClose} />
                <p className={styles.message} role={error ? 'alert' : 'status'}>
                    {error || 'Загрузка карточки…'}
                </p>
            </>
        )
    }

    const { type, value } = editor
    const { title, newTitle } = configs[type]
    const assignment = type === 'positions' && value.id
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
            sections={assignment ? { assignment: 'Закрепление сотрудника' } : undefined}
            page={page}
            onChange={setPage}>
            {error && <p className={styles.error} role="alert">{error}</p>}
            {error && refresh}
            {busy && <p role="status">Загрузка…</p>}
            {page === 'general' ? form : <PositionAssignment model={model} />}
        </RecordCard>
    )
}
