import React from "react"
import Metric from '../../../TestStructure/Summary/Metric'
import { getQuestionFields } from '../helpers'
import styles from './Question.module.css'

export default function Question({ item }) {
    const fields = getQuestionFields(item)

    return (
        <li className={styles.question}>
            <h4>{item.question_title}</h4>
            <p>{item.question_content}</p>
            <dl>
                {fields.map(([name, value]) => (
                    <Metric key={name} label={name} value={value} />
                ))}
            </dl>
        </li>
    )
}
