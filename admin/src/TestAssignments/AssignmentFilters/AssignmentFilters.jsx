import React from "react"
import Button from '../../Button'
import CardField from '../../RecordCard/CardField'
import CardMessage from '../../RecordCard/CardMessage'
import { getSourceLabels, getStatusLabels } from '../AssignmentCard/helpers'
import FilterRelations from './FilterRelations'
import FilterSelect from './FilterSelect'
import { getFilterForm } from './helpers'
import styles from './AssignmentFilters.module.css'

export default function AssignmentFilters({ model }) {
    const { state, onUnauthorized } = model
    if (!state.filtersOpen) {
        return null
    }
    const { card, change, update, apply, reset } = getFilterForm(model)
    const fields = { card, update }
    const date = { ...fields, type: 'datetime-local', wide: true }
    const statuses = getStatusLabels()
    const sources = getSourceLabels()

    return (
        <form className={styles.panel} onSubmit={apply}
            aria-label="Фильтры назначений">
            <FilterSelect {...fields} name="status" label="Статус"
                labels={statuses} />
            <FilterSelect {...fields} name="source_type" label="Источник"
                labels={sources} />
            <CardField {...fields} wide name="operation_id"
                label="UUID операции" />
            <FilterRelations card={card} change={change}
                onUnauthorized={onUnauthorized} />
            <CardField {...date} name="available_from" label="Доступен с" />
            <CardField {...date} name="due_from" label="Срок окончания от" />
            <CardField {...date} name="due_to" label="Срок окончания до" />
            <div className={styles.actions}>
                <Button type="submit">Применить</Button>
                <Button type="button" onClick={reset}>Сбросить</Button>
                <CardMessage error={state.filterError} />
            </div>
        </form>
    )
}
