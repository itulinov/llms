import React from "react"
import Breakdown from './Breakdown'
import Grid from './Grid'
import Pages from './Pages'
import Toolbar from './Toolbar'
import { getCurrentRow, getTable } from './helpers'
import styles from './Reports.module.css'

export default function Reports({ analytics, select }) {
    const { applied, data, mode, page, selected, selectRow } = analytics
    const [expanded, setExpanded] = React.useState(null)
    const prepare = () => getTable(data, applied, mode)
    const table = React.useMemo(prepare, [data, applied, mode])
    const root = React.useRef(null)
    const restore = React.useRef(false)
    React.useLayoutEffect(() => {
        if (table && restore.current) {
            root.current.focus()
            restore.current = false
        }
    }, [table])

    if (!table) {
        if (expanded) {
            setExpanded(null)
        }
        return null
    }

    function open(key) {
        selectRow(key)
        setExpanded(key)
    }

    const sort = order => {
        restore.current = true
        analytics.sortBy(order)
    }
    const move = offset => {
        restore.current = true
        page(offset)
    }
    const close = () => setExpanded(null)
    const row = getCurrentRow(table, selected)
    const detail = row && expanded === row.key
        ? <Breakdown row={row} analytics={analytics} select={select}
            close={close} /> : null
    const hideEmpty = Boolean(table.rows.length || table.missing)

    return (
        <section ref={root} className={styles.root} aria-label="Табличный отчёт"
            tabIndex="-1">
            <Toolbar table={table} analytics={analytics} row={row} open={open} />
            <p role="status" hidden={hideEmpty}>Нет данных по этим фильтрам.</p>
            <Grid analytics={analytics} table={table} open={open} sort={sort} />
            <Pages table={table} move={move} />
            {detail}
        </section>
    )
}
