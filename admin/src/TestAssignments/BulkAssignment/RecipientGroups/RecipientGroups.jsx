import React from "react"
import RecipientGroup from './RecipientGroup'
import SelectedRecipients from '../SelectedRecipients'
import { getRecipientGroups } from '../../RecipientPicker/helpers'
import styles from './RecipientGroups.module.css'

export default function RecipientGroups({ model }) {
    const { card, update } = model
    const groups = getRecipientGroups()
    const toggle = event => update(event.target.name, event.target.checked)
    return (
        <div className={styles.groups}>
            <p>
                Достаточно совпадения по одному критерию. Учитываются все
                действующие должности. Сотрудник получит тест один раз.
            </p>
            {groups.map(group => (
                <RecipientGroup key={group.field} group={group} model={model} />
            ))}
            <label>
                <input type="checkbox" checked={card.include_descendants}
                    name="include_descendants" onChange={toggle} />
                Включая дочерние подразделения
            </label>
            <label>
                <input type="checkbox" checked={card.include_reassignments}
                    name="include_reassignments" onChange={toggle} />
                Повторно назначить сотрудникам с завершёнными назначениями
            </label>
            <SelectedRecipients model={model} field="excluded_collaborator_ids"
                label="Исключены вручную" />
        </div>
    )
}
