import React from "react"
import RecordTable from '../../AdminWorkspace/RecordTable'
import Button from '../../Button'
import Input from '../../Input'
import FilterSelect from '../AssignmentFilters/FilterSelect'
import FilterVersion from '../AssignmentFilters/FilterVersion'
import { getSourceLabels, getStatusLabels } from '../AssignmentCard/helpers'
import { useRelatedAssignments } from './useRelatedAssignments'
import styles from './RelatedAssignments.module.css'

export default function RelatedAssignments({ links }) {
    const model = useRelatedAssignments(links)
    const { table, canOpen, search, changeQuery, changeFilters, update } = model
    const { state, selected, open, result } = table
    const fields = { card: state.filters, update }
    const statuses = getStatusLabels()
    const sources = getSourceLabels()
    const test = links.scope.test_id
    const card = { ...state.filters, test_id: test }
    const version = test && (
        <FilterVersion card={card} change={changeFilters}
            onUnauthorized={links.onUnauthorized} />
    )
    const openSelected = event => open(selected, event)
    const hideEmpty = result.busy || Boolean(result.error) || result.total > 0
    const disabled = !canOpen
    const focusSearch = Boolean(links.scope.operation_id)

    function preventSave(event) {
        if (event.key === 'Enter') {
            event.preventDefault()
        }
    }

    return (
        <section className={styles.root} aria-label="Связанные назначения">
            <div className={styles.filters}>
                <Input type="search" ref={search} aria-label="Поиск назначений"
                    placeholder="Поиск назначений" value={state.q}
                    autoFocus={focusSearch}
                    onChange={changeQuery} onKeyDown={preventSave} />
                <FilterSelect {...fields} name="status" label="Статус"
                    labels={statuses} />
                <FilterSelect {...fields} name="source_type" label="Источник"
                    labels={sources} />
                {version}
            </div>
            <RecordTable model={table} />
            <p hidden={hideEmpty}>Назначений не найдено.</p>
            <Button type="button" className={styles.touch} onClick={openSelected}
                disabled={disabled}>
                Открыть выбранную запись
            </Button>
        </section>
    )
}
