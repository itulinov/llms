import React from "react"
import Input from '../../../../../Input'
import { getOptionTitle } from '../../../helpers'
import styles from './Option.module.css'

export default function Option({ row, selected, toggle }) {
    const title = getOptionTitle(row)
    const checked = selected.includes(row.id)
    const disabled = !checked && selected.length >= 100
    const change = event => toggle(row, event.target.checked)

    return (
        <label className={styles.option}>
            <Input type="checkbox" value={row.id} checked={checked}
                disabled={disabled} onChange={change} />
            <span>{title}<small>{row.id}</small></span>
        </label>
    )
}
