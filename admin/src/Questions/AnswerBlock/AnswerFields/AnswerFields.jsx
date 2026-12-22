import React from "react"
import Input from '../../../Input'
import { getQuestionTypes } from '../../answers'
import styles from './AnswerFields.module.css'

export default function AnswerFields({ type, answer, textLabel, onChange }) {
    const types = getQuestionTypes()
    if (type === types.numerical) {
        return (
            <div className={styles.pair}>
                <label>
                    Значение
                    <Input name="value" type="text" inputMode="decimal"
                        value={answer.value} onChange={onChange} />
                </label>
                <label>
                    Допустимое отклонение
                    <Input name="tolerance" type="text" inputMode="decimal"
                        value={answer.tolerance} onChange={onChange} />
                </label>
            </div>
        )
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
