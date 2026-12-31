import React from "react"
import Button from '../../Button'
import RelationPicker from '../../EntityLookup/RelationPicker'
import CardField from '../../RecordCard/CardField'
import CardMessage from '../../RecordCard/CardMessage'
import Relations from '../../TestAssignments/AssignmentFilters/FilterRelations'
import FilterSelect from '../../TestAssignments/AssignmentFilters/FilterSelect'
import { getFilterForm } from '../../TestAssignments/AssignmentFilters/helpers'
import { getOutcomeLabels, getValidityLabels } from '../helpers'
import { getResultFilters, getSnapshotPickers } from './helpers'
import styles from './ResultFilters.module.css'

export default function ResultFilters({ model }) {
    const { state, onUnauthorized } = model
    if (!state.filtersOpen) {
        return null
    }
    const form = getFilterForm(model, getResultFilters)
    const { card, change, update, apply, reset } = form
    const fields = { card, update }
    const date = { ...fields, type: 'datetime-local', wide: true }
    const outcomes = getOutcomeLabels()
    const states = getValidityLabels()
    const { org, subdivision } = getSnapshotPickers(form, onUnauthorized)

    return (
        <form className={styles.panel} onSubmit={apply}
            aria-label="Фильтры результатов">
            <Relations card={card} change={change}
                onUnauthorized={onUnauthorized} />
            <div className={styles.relations}>
                <RelationPicker {...org} label="Организация"
                    objectName="организацию" />
                <RelationPicker {...subdivision} label="Подразделение"
                    objectName="подразделение" />
            </div>
            <FilterSelect {...fields} name="validity" labels={states}
                label="Состояние результата" />
            <FilterSelect {...fields} name="outcome" labels={outcomes}
                label="Результат прохождения" />
            <CardField {...date} name="finished_from"
                label="Дата завершения от" />
            <CardField {...date} name="finished_to" label="Дата завершения до" />
            <div className={styles.actions}>
                <Button type="submit">Применить</Button>
                <Button type="button" onClick={reset}>Сбросить</Button>
                <CardMessage error={state.filterError} />
            </div>
        </form>
    )
}
