import React from "react"
import SectionSettings from '../../SectionSettings'
import styles from './TestPanel.module.css'

export default function TestPanel({ id, item, model, children }) {
    const hidden = model.page !== id
    const panel = item.nested
        ? <SectionSettings item={item} model={model} />
        : children

    return (
        <div hidden={hidden} data-page={id} tabIndex={-1}>
            <h2 className={styles.title}>{item.label}</h2>
            {panel}
        </div>
    )
}
