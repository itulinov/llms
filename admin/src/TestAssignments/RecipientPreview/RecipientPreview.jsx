import React from "react"
import { publicationText } from '../AssignmentCard/publications'
import SelectedRecipients from '../BulkAssignment/SelectedRecipients'
import PreviewCounts from './PreviewCounts'
import PreviewToolbar from './PreviewToolbar'
import CandidateRow from './CandidateRow'
import styles from './RecipientPreview.module.css'

export default function RecipientPreview({ model }) {
    const { preview, card, exclude } = model
    if (!preview) {
        return (
            <div className={styles.empty}>
                <p>Рассчитайте состав получателей перед назначением.</p>
                <SelectedRecipients model={model}
                    field="excluded_collaborator_ids" label="Исключены вручную" />
            </div>
        )
    }
    const title = publicationText(card)
    const { items, counts, total } = preview
    const filled = total > 0
    const empty = !filled
    return (
        <section className={styles.preview}>
            <h2>{title}</h2>
            <PreviewCounts counts={counts} />
            <PreviewToolbar model={model} />
            <p role="status" hidden={filled}>Нет сотрудников в выборке</p>
            <div hidden={empty} className={styles.scroll} tabIndex={0}
                key={items[0]?.collaborator_id}>
                <table aria-label="Состав получателей">
                    <thead>
                        <tr>
                            <th>ФИО</th>
                            <th>Должность</th>
                            <th>Подразделение</th>
                            <th>Организация</th>
                            <th>Основания</th>
                            <th>Решение</th>
                            <th>Причина исключения</th>
                            <th>Действие</th>
                        </tr>
                    </thead>
                    <tbody>
                        {items.map(row => (
                            <CandidateRow key={row.collaborator_id} row={row}
                                exclude={exclude} />
                        ))}
                    </tbody>
                </table>
            </div>
        </section>
    )
}
