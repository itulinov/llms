import React from "react"
import RelatedRecords from '../../AdminWorkspace/RelatedRecords'
import FilterSelect from '../AssignmentFilters/FilterSelect'
import FilterVersion from '../AssignmentFilters/FilterVersion'
import { getSourceLabels, getStatusLabels } from '../AssignmentCard/helpers'
import { useRelatedAssignments } from './useRelatedAssignments'
import styles from './RelatedAssignments.module.css'

export default function RelatedAssignments({ links }) {
    const model = useRelatedAssignments(links)
    const { table, changeFilters, update } = model
    const fields = { card: table.state.filters, update }
    const statuses = getStatusLabels()
    const sources = getSourceLabels()
    const test = links.scope.test_id
    const card = { ...table.state.filters, test_id: test }
    const version = test && (
        <FilterVersion card={card} change={changeFilters}
            onUnauthorized={links.onUnauthorized} />
    )
    const focusSearch = Boolean(links.scope.operation_id)

    return (
        <RelatedRecords model={model} filterClass={styles.filters}
            placeholder="Поиск назначений" empty="Назначений не найдено."
            autoFocus={focusSearch}>
            <FilterSelect {...fields} name="status" label="Статус"
                labels={statuses} />
            <FilterSelect {...fields} name="source_type" label="Источник"
                labels={sources} />
            {version}
        </RelatedRecords>
    )
}
