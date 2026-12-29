import React from "react"
import Navigation from '../Navigation'
import Timing from '../Timing'
import { useTimer } from '../Timing/useTimer'
import Attempts from './Attempts'
import Choice from './Choice'
import Hint from './Hint'
import Match from './Match'
import Progress from './Progress'
import Ranking from './Ranking'
import TextAnswer from './TextAnswer'
import { getEditorByType } from './helpers'
import styles from './Question.module.css'

export default function Question({ player }) {
    const { state, draft, change, editorDisabled } = player
    const { question, display } = state
    const instructions = state.section_instructions
    const title = React.useId()
    const name = display.show_section_name ? state.section_name : ''
    const number = display.show_question_number
        ? 'Вопрос ' + state.question_number
        : ''
    const editors = { Choice, Match, Ranking, TextAnswer }
    const editor = getEditorByType(question, draft, editors)
    const { Editor, rows, hint, match } = editor
    const props = { question, draft, change, match }
    const remaining = useTimer(player.response, player.refresh, player.disabled)
    const readOnly = editorDisabled || state.answer_locked || remaining.expired

    return (
        <section className={styles.question}>
            <div className={styles.summary}>
                <Progress state={state} />
                <Timing remaining={remaining} display={display} />
            </div>
            <div className={styles.panel}>
                <p className={styles.name}>{name}</p>
                <p className={styles.instructions}>{instructions}</p>
                <div>
                    <p className={styles.number}>{number}</p>
                    <h2 tabIndex="-1" id={title}>{question.content}</h2>
                </div>
                <fieldset disabled={readOnly} aria-labelledby={title}>
                    <p className={styles.hint}>{hint}</p>
                    {rows.map((row, index) => (
                        <Editor key={row.id} {...props} row={row} index={index} />
                    ))}
                </fieldset>
                <Hint key={question.item_id} text={question.hint} />
                <Attempts player={player} />
                <Navigation player={player} />
            </div>
        </section>
    )
}
