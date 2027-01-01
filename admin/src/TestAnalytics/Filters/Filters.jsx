import React from "react"
import Button from '../../Button'
import Period from './Period'
import FilterField from './FilterField'
import Picker from './Picker'
import { getControls } from './helpers'
import styles from './Filters.module.css'

export default function Filters({ model }) {
    const { state, updateState, analytics } = model
    const { draft, refresh, reset, apply, options, issue } = analytics
    const expanded = Boolean(state.filtersOpen)
    const fields = getControls(draft, expanded, analytics.data)
    const toggle = () => updateState({ filtersOpen: !expanded })
    const title = expanded ? 'Скрыть дополнительные фильтры' :
        'Дополнительные фильтры'
    const name = options.query?.name
    const picker = name ? <Picker name={name} analytics={analytics} /> : null
    const valid = !issue
    const unavailable = analytics.busy || !analytics.data

    function submit(event) {
        event.preventDefault()
        apply()
    }

    return (
        <>
            <form className={styles.panel} onSubmit={submit}
                aria-label="Фильтры аналитики">
                <Period analytics={analytics} />
                {fields.map(field => (
                    <FilterField key={field.name} field={field}
                        analytics={analytics} />
                ))}
                <div className={styles.actions}>
                    <Button type="submit">Применить</Button>
                    <Button type="button" onClick={reset}>Сбросить</Button>
                    <Button type="button" onClick={refresh}>Обновить</Button>
                    <Button type="button" aria-expanded={expanded}
                        onClick={toggle}>{title}</Button>
                    <Button type="button" aria-haspopup="dialog"
                        disabled={unavailable} onClick={analytics.openExport}>
                        Экспорт
                    </Button>
                    <span role="alert" hidden={valid}>{issue?.message}</span>
                </div>
            </form>
            {picker}
        </>
    )
}
