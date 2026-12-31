import React from "react"
import RelatedRecords from '../../AdminWorkspace/RelatedRecords'
import FilterSelect from '../../TestAssignments/AssignmentFilters/FilterSelect'
import FilterVersion from '../../TestAssignments/AssignmentFilters/FilterVersion'
import { getOutcomeLabels, getValidityLabels } from '../helpers'
import { useRelatedResults } from './useResultLinks'
import styles from './RelatedResults.module.css'

export default function RelatedResults({ links }) {
    const model = useRelatedResults(links)
    const { table, changeFilters, update } = model
    const card = { ...table.state.filters, ...links.scope }
    const fields = { card, update }
    const outcomes = getOutcomeLabels()
    const states = getValidityLabels()
    const version = card.test_id && (
        <FilterVersion card={card} change={changeFilters}
            onUnauthorized={links.onUnauthorized} />
    )

    return (
        <RelatedRecords model={model} filterClass={styles.filters}
            placeholder="Поиск результатов" empty="Результатов не найдено.">
            <FilterSelect {...fields} name="validity" labels={states}
                label="Состояние результата" />
            <FilterSelect {...fields} name="outcome" labels={outcomes}
                label="Результат прохождения" />
            {version}
        </RelatedRecords>
    )
}
