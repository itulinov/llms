import React from "react"
import { getQuestionTypes } from '../../answers'
import NumericCondition from './NumericCondition'
import TextCondition from './TextCondition'
import styles from './AnswerFields.module.css'

export default function AnswerFields({ type, answer, textLabel, onChange }) {
    const types = getQuestionTypes()
    if (type === types.gap) {
        return (
            <TextCondition answer={answer} textLabel={textLabel}
                onChange={onChange} />
        )
    }

    if (type === types.numerical) {
        return <NumericCondition answer={answer} onChange={onChange} />
    }

    if (type === types.match) {
        return (
            <div className={styles.pair}>
                <label>
                    Левый элемент
                    <textarea name="left" rows={3}
                        value={answer.left.text} onChange={onChange} />
                </label>
                <label>
                    Правый элемент
                    <textarea name="right" rows={3}
                        value={answer.right.text} onChange={onChange} />
                </label>
            </div>
        )
    }

    return (
        <label>
            {textLabel}
            <textarea name="text" rows={3}
                value={answer.text} onChange={onChange} />
        </label>
    )
}
