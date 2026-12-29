import React from "react"
import Input from '../../../../../Input'
import { getOperandLabelByField } from '../../../../conditions'
import styles from './Operand.module.css'

export default function Operand({ name, answer, onChange }) {
    const label = getOperandLabelByField(name, answer.operator)
    const value = answer[name]

    return (
        <label className={styles.field}>
            {label}
            <Input name={name} type="text" inputMode="decimal"
                value={value} onChange={onChange} />
        </label>
    )
}
