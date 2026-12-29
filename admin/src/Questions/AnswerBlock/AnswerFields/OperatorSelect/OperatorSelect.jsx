import React from "react"
import Select from '../../../../Select'
import styles from './OperatorSelect.module.css'

export default function OperatorSelect({ labels, value, onChange }) {
    const entries = Object.entries(labels)
    const options = entries.map(([code, label]) => (
        <option key={code} value={code}>{label}</option>
    ))

    return (
        <label className={styles.field}>
            Условие
            <Select name="operator" value={value} onChange={onChange}>
                {options}
            </Select>
        </label>
    )
}
