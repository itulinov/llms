import React from "react"
import {
    default as RecordFields
} from '../../../../../TestAssignments/AssignmentCard/RecordFields'
import {
    default as Conditions
} from '../../../../../Tests/TestCard/Preview/Result/Review/Conditions'
import AnswerHistory from '../../AnswerHistory'
import { getQuestionFields, getQuestionReview } from '../helpers'
import Options from '../Options'
import styles from './Details.module.css'

export default function Details({ expanded, row, model }) {
    if (!expanded) {
        return null
    }

    const fields = getQuestionFields(row)
    const review = getQuestionReview(row)
    const hideNote = row.max_attempts !== 1
    const hideFeedback = !row.feedback
    const hideExplanation = !row.explanation

    return (
        <div className={styles.details}>
            <RecordFields fields={fields} />
            <p hidden={hideNote}>
                При лимите 1 сохранение и очистка ответа не увеличивают
                счётчик отправок.
            </p>
            <Options row={row} />
            <Conditions answerLabel="Ответ сотрудника" {...review} />
            <div hidden={hideFeedback} className={styles.feedback}>
                <h4>Обратная связь</h4>
                <p>{row.feedback}</p>
            </div>
            <div hidden={hideExplanation}>
                <h4>Объяснение правильного ответа</h4>
                <p>{row.explanation}</p>
            </div>
            <AnswerHistory model={model} />
        </div>
    )
}
