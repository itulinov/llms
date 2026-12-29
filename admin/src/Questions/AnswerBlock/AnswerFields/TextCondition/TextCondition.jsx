import React from "react"
import { getTextOperatorLabels } from '../../../conditions'
import OperatorSelect from '../OperatorSelect'
import styles from './TextCondition.module.css'

export default function TextCondition({ answer, textLabel, onChange }) {
    const labels = getTextOperatorLabels()

    return (
        <div className={styles.root}>
            <OperatorSelect labels={labels} value={answer.operator}
                onChange={onChange} />
            <label>
                {textLabel}
                <textarea name="text" rows={3}
                    value={answer.text} onChange={onChange} />
            </label>
        </div>
    )
}
