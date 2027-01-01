import React from "react"
import Button from '../../../../Button'
import { getOptionEntry, getOptionKey, getOptionPage } from '../../helpers'
import Option from './Option'
import styles from './Matches.module.css'

export default function Matches({ rows, setRows, analytics }) {
    const { options, retryOptions, searchOptions } = analytics
    const { data, query, error } = options

    if (error) {
        return (
            <div role="alert" className={styles.error}>
                {error.message}
                <Button onClick={retryOptions}>Повторить</Button>
            </div>
        )
    }

    if (!data) {
        return <p role="status" className={styles.message}>Идёт поиск…</p>
    }

    const { previous, next, label } = getOptionPage(query, data)
    const back = () => searchOptions({ ...query, offset: previous })
    const forward = () => searchOptions({ ...query, offset: next })
    const first = previous === null
    const last = next === null
    const selected = rows.map(getOptionKey)
    const optionsList = data.items.map(getOptionEntry)

    function toggle(row, checked) {
        const keep = row.revision ? [] : rows
        const updated = checked ? [...keep, row] :
            rows.filter(item => item.id !== row.id)
        setRows(updated)
    }

    return (
        <>
            <div className={styles.list}>
                {optionsList.map(({ key, row }) => (
                    <Option key={key} row={row}
                        selected={selected} toggle={toggle} />
                ))}
            </div>
            <div className={styles.pages}>
                <span role="status">{label}</span>
                <Button type="button" disabled={first} onClick={back}>
                    Назад
                </Button>
                <Button type="button" disabled={last} onClick={forward}>
                    Далее
                </Button>
            </div>
        </>
    )
}
