import React from "react"
import Solution from './Solution'
import styles from './Conditions.module.css'

export default function Conditions(props) {
    const { actual, correct, conditions, answerLabel = 'Ваш ответ' } = props
    if (actual === undefined) {
        return null
    }

    const prompt = conditions?.length === 1
        ? 'Условие правильного ответа'
        : 'Достаточно выполнить одно из условий'
    const label = conditions ? prompt : 'Правильный ответ'
    const solutions = conditions ?? [correct]

    return (
        <dl className={styles.answers}>
            <dt>{answerLabel}</dt>
            <dd>{actual}</dd>
            <dt>{label}</dt>
            {solutions.map((text, index) => (
                <Solution key={index} text={text} />
            ))}
        </dl>
    )
}
