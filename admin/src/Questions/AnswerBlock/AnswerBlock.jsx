import React from "react"
import AnswerChoice from './AnswerChoice'
import AnswerFields from './AnswerFields'
import styles from './AnswerBlock.module.css'

export default function AnswerBlock(props) {
    const { type, answer, index, count, labels, actions } = props
    const position = index + 1
    const name = 'Ответ ' + position
    const first = index === 0
    const last = position === count
    const moveUp = () => actions.move(index, -1)
    const moveDown = () => actions.move(index, 1)
    const remove = () => actions.remove(index)
    const change = event => actions.change(index, event)
    const checked = !labels.warning && answer.is_correct

    return (
        <div className={styles.block} role="group" aria-label={name}
            data-answer-index={index}>
            <div className={styles.header}>
                <span className={styles.position}>{position}.</span>
                <AnswerChoice control={labels.control} checked={checked}
                    onChange={change} />
                <div className={styles.actions}>
                    <button type="button" disabled={first} onClick={moveUp}
                        aria-label="Переместить вверх" title="Переместить вверх">
                        ↑
                    </button>
                    <button type="button" disabled={last} onClick={moveDown}
                        aria-label="Переместить вниз" title="Переместить вниз">
                        ↓
                    </button>
                    <button type="button" className={styles.remove}
                        aria-label="Удалить ответ" title="Удалить ответ"
                        onClick={remove}>
                        <svg viewBox="0 0 24 24" width="17" height="17"
                            aria-hidden="true" fill="none" stroke="currentColor"
                            strokeWidth="1.7" strokeLinecap="round">
                            <path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15" />
                            <path d="M10 10v7m4-7v7" />
                        </svg>
                    </button>
                </div>
            </div>
            <AnswerFields type={type} answer={answer} textLabel={labels.text}
                onChange={change} />
        </div>
    )
}
