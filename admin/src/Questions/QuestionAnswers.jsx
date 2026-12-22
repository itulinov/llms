import React from "react"
import AnswerBlock from './AnswerBlock'
import ChoiceLimit from './ChoiceLimit'
import { getAnswerLabelsByType } from './helpers'
import { useQuestionAnswers } from './useQuestionAnswers'
import styles from './QuestionAnswers.module.css'

export default function QuestionAnswers({ card, updateData }) {
    const { answers } = card.data
    const actions = useQuestionAnswers(card, updateData)
    const labels = getAnswerLabelsByType(card.type, answers)
    const hideWarning = !labels.warning
    const count = answers.length

    return (
        <section className={styles.root} aria-label="Ответы">
            <ChoiceLimit card={card} updateData={updateData} />
            <div className={styles.header}>
                <h3>Ответы</h3>
                <button ref={actions.addButton} type="button" data-field="answers"
                    className={styles.add} onClick={actions.add}>
                    <span aria-hidden="true">+</span> {labels.add}
                </button>
            </div>
            <p className={styles.warning} role="alert" hidden={hideWarning}>
                {labels.warning}
            </p>
            <div className={styles.list} ref={actions.list}>
                {answers.map((answer, index) => (
                    <AnswerBlock key={answer.id} answer={answer}
                        type={card.type} labels={labels} actions={actions}
                        index={index} count={count} />
                ))}
            </div>
        </section>
    )
}
