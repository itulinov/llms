import React from "react"
import SectionRow from './SectionRow'
import styles from './Sections.module.css'

export default function Sections({ model }) {
    const { card, setPage, reorderSection, confirmRemoval } = model
    const actions = { open: setPage, move: reorderSection, confirmRemoval }
    const last = card.sections.length - 1

    return (
        <div className={styles.list}>
            <table aria-label="Разделы теста">
                <thead>
                    <tr>
                        <th>Порядок</th>
                        <th>Код</th>
                        <th>Название</th>
                        <th>Всего вопросов</th>
                        <th>К выдаче</th>
                        <th>Обязательных вопросов</th>
                        <th>Проходной балл (%)</th>
                        <th>Длительность (мин.)</th>
                        <th>Действия</th>
                    </tr>
                </thead>
                <tbody>
                    {card.sections.map((section, index) => (
                        <SectionRow key={section.id} section={section}
                            index={index} last={last} actions={actions} />
                    ))}
                </tbody>
            </table>
        </div>
    )
}
