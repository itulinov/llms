import React from "react"
import Input from '../../../../Input'
import {
    getExtraFieldByOperator,
    getNumericOperatorLabels,
    getOperandLabelByField
} from '../../../conditions'
import OperatorSelect from '../OperatorSelect'
import styles from './NumericCondition.module.css'

export default function NumericCondition({ answer, onChange }) {
    const { operator } = answer
    const labels = getNumericOperatorLabels()
    const extra = getExtraFieldByOperator(operator)
    const fields = extra ? ['value', extra] : ['value']
    const inputs = fields.map(name => {
        const label = getOperandLabelByField(name, operator)
        const value = answer[name]
        return (
            <label key={name}>
                {label}
                <Input name={name} type="text" inputMode="decimal"
                    value={value} onChange={onChange} />
            </label>
        )
    })

    return (
        <div className={styles.root}>
            <OperatorSelect labels={labels} value={operator}
                onChange={onChange} />
            <div className={styles.operands}>{inputs}</div>
        </div>
    )
}
