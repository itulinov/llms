import React from "react"
import Button from '../../../../Button'
import { getSectionName } from '../../../sections'
import { formatRange, getThresholdTextByMode } from '../../../summary'
import styles from './SectionRow.module.css'

export default function SectionRow(props) {
    const { section, index, last, actions, summary } = props
    const { id } = section
    const code = section.code || '—'
    const threshold = getThresholdTextByMode(summary)
    const range = formatRange(summary)
    const minutes = section.time_limit_minutes || '—'
    const { total, selected, required, warnings } = summary
    const warning = warnings.join('\n')
    const count = selected ?? '—'
    const name = getSectionName(section)
    const openLabel = 'Открыть раздел «' + name + '»'
    const position = index + 1
    const first = index === 0
    const final = index === last
    const only = last === 0
    const hint = only ? 'Последний раздел удалить нельзя' : undefined
    const open = () => actions.open(id)
    const up = () => actions.move(id, -1)
    const down = () => actions.move(id, 1)
    const remove = () => actions.confirmRemoval(section)

    return (
        <tr className={styles.row}>
            <td data-label="Порядок">{position}</td>
            <td data-label="Код">{code}</td>
            <td data-label="Название">
                <Button type="button" className={styles.name}
                    aria-label={openLabel} onClick={open}>{name}</Button>
                <div className={styles.warning}>{warning}</div>
            </td>
            <td data-label="Всего вопросов">{total}</td>
            <td data-label="К выдаче">{count}</td>
            <td data-label="Обязательных вопросов">{required}</td>
            <td data-label="Проходной балл">{threshold}</td>
            <td data-label="Баллы к выдаче">{range}</td>
            <td data-label="Длительность (мин.)">{minutes}</td>
            <td>
                <div className={styles.actions}>
                    <Button type="button" disabled={first} onClick={up}
                        aria-label="Переместить выше">↑</Button>
                    <Button type="button" disabled={final} onClick={down}
                        aria-label="Переместить ниже">↓</Button>
                    <Button type="button" disabled={only} onClick={remove}
                        title={hint}>Удалить</Button>
                </div>
            </td>
        </tr>
    )
}
