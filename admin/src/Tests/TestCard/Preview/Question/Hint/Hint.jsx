import React from "react"
import Button from '../../../../../Button'
import { hasQuestionText } from '../../../../../Questions/conditions'
import styles from './Hint.module.css'

export default function Hint({ text }) {
    const id = React.useId()
    const [expanded, setExpanded] = React.useState(false)
    if (!hasQuestionText(text)) {
        return null
    }

    const hidden = !expanded
    const toggle = () => setExpanded(hidden)

    return (
        <div className={styles.hint}>
            <Button type="button" aria-expanded={expanded} aria-controls={id}
                onClick={toggle}>
                Подсказка
            </Button>
            <p id={id} hidden={hidden}>{text}</p>
        </div>
    )
}
