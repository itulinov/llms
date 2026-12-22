import React from "react"
import CardField from '../../../../RecordCard/CardField'
import Select from '../../../../Select'
import { getSectionSummary, getSelectionModes } from '../../../sections'
import styles from './Selection.module.css'

export default function Selection({ section, update }) {
    const modes = getSelectionModes()
    const all = section.selection_mode === modes.all
    const { total, required, selected, warnings } = getSectionSummary(section)
    const count = selected ?? '—'
    const summary = 'Всего вопросов — ' + total + '. К выдаче — ' + count +
        '. Обязательных — ' + required + '.'
    const warning = warnings.join('\n')

    function change(event) {
        update(event.target.name, event.target.value)
    }

    return (
        <div className={styles.group}>
            <label>
                Выбор вопросов
                <Select name="selection_mode" value={section.selection_mode}
                    onChange={change}>
                    <option value="all">Все вопросы</option>
                    <option value="random">Случайная выборка</option>
                </Select>
            </label>
            <div hidden={all} className={styles.count}>
                <CardField card={section} update={update} name="selection_count"
                    label="Количество выдаваемых вопросов" />
            </div>
            <label>
                Порядок вопросов
                <Select name="order_mode" value={section.order_mode}
                    onChange={change}>
                    <option value="sequential">Последовательный</option>
                    <option value="random">Случайный</option>
                </Select>
            </label>
            <div className={styles.summary} aria-live="polite">
                {summary}
                <div className={styles.warning}>{warning}</div>
            </div>
        </div>
    )
}
