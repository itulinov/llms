import React from "react"
import Button from '../../../Button'
import Choice from '../../Filters/Choice'
import { getQuestionActions } from '../../Questions/helpers'
import styles from './Toolbar.module.css'

export default function Toolbar({ table, analytics, row, open }) {
    const { applied, selectReport, sortBy, showColumns } = analytics
    const { selector, sort, scope } = table
    const change = (key, value) => showColumns(value)
    const modes = selector ? <Choice field={selector} update={change} /> : null
    const clear = () => sortBy(undefined)
    const noSort = !sort
    const disabled = !row
    const expand = () => open(row.key)
    const actions = getQuestionActions(applied.report)
    const links = actions.map(action => {
        const navigate = () => selectReport(action.report, action.patch)
        return (
            <Button key={action.report} type="button" onClick={navigate}>
                {action.label}
            </Button>
        )
    })

    return (
        <div className={styles.root}>
            <h2>Табличный отчёт</h2>
            {modes}
            <Button type="button" onClick={expand} disabled={disabled}>
                Открыть выбранную строку
            </Button>
            {links}
            <Button type="button" hidden={noSort} onClick={clear}>
                Сбросить сортировку · {sort}
            </Button>
            <p>{scope}</p>
        </div>
    )
}
