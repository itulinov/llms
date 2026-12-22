import React from "react"
import CardField from '../../RecordCard/CardField'
import Select from '../../Select'
import {
    canChangeQuestionType,
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../helpers'
import styles from './GeneralFields.module.css'

export default function GeneralFields({ card, update }) {
    const fields = { card, update }
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    const typeLabels = Object.entries(types)
    const statusLabels = Object.entries(statuses)
    const typeOptions = typeLabels.map(([value, label]) => (
        <option key={value} value={value}>{label}</option>
    ))
    const statusOptions = statusLabels.map(([value, label]) => (
        <option key={value} value={value}>{label}</option>
    ))
    const typeLocked = !canChangeQuestionType(card.data)

    function change(event) {
        const { name, value } = event.target
        update(name, value)
    }

    return (
        <>
            <div className={styles.group}>
                <CardField {...fields} name="code" label="Код" />
                <CardField {...fields} name="title" label="Заголовок"
                    wide required />
                <label>
                    Тип
                    <Select name="type" value={card.type} disabled={typeLocked}
                        onChange={change} required>
                        {typeOptions}
                    </Select>
                </label>
                <label>
                    Статус
                    <Select name="status" value={card.status}
                        onChange={change} required>
                        {statusOptions}
                    </Select>
                </label>
            </div>
            <CardField {...fields} name="default_points" label="Баллы" required />
            <label className={styles.content}>
                Вопрос
                <textarea name="content" rows={6}
                    value={card.content} onChange={change} />
            </label>
        </>
    )
}
