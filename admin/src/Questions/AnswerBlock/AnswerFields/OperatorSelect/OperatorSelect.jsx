import React from "react"
import Select from '../../../../Select'
import OperatorOption from './OperatorOption'
import styles from './OperatorSelect.module.css'

export default function OperatorSelect({ labels, value, onChange }) {
    const entries = Object.entries(labels)

    return (
        <label className={styles.field}>
            Условие
            <Select name="operator" value={value} onChange={onChange}>
                {entries.map(([code, label]) => (
                    <OperatorOption key={code} code={code} label={label} />
                ))}
            </Select>
        </label>
    )
}
