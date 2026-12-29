import React from "react"
import {
    getExtraFieldByOperator,
    getNumericOperatorLabels
} from '../../../conditions'
import OperatorSelect from '../OperatorSelect'
import Operand from './Operand'
import styles from './NumericCondition.module.css'

export default function NumericCondition({ answer, onChange }) {
    const { operator } = answer
    const labels = getNumericOperatorLabels()
    const extra = getExtraFieldByOperator(operator)
    const fields = extra ? ['value', extra] : ['value']

    return (
        <div className={styles.root}>
            <OperatorSelect labels={labels} value={operator}
                onChange={onChange} />
            <div className={styles.operands}>
                {fields.map(name => (
                    <Operand key={name} name={name} answer={answer}
                        onChange={onChange} />
                ))}
            </div>
        </div>
    )
}
