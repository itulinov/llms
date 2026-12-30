import React from "react"
import Button from '../../../../../Button'
import Input from '../../../../../Input'
import { getPlacementAttempts } from '../../../../structure'
import styles from './PlacementAttempts.module.css'

export default function PlacementAttempts({ path, item, question, edit }) {
    const [editing, setEditing] = React.useState(false)
    const attempts = getPlacementAttempts(item, question)
    const { inherited, source, value, limit } = attempts
    const name = path + '.max_answer_attempts'
    const input = editing ? item.max_answer_attempts : value
    const start = () => setEditing(true)
    const finish = () => setEditing(false)
    const change = event => edit({ max_answer_attempts: event.target.value })
    const reset = () => edit({ max_answer_attempts: '' })
    const description = limit == null
        ? 'Лимит банка неизвестен.'
        : source + '. В банке — ' + limit + '.'
    const resetLabel = limit == null
        ? 'Вернуть лимит из банка'
        : 'Вернуть ' + limit + ' из банка'

    return (
        <td data-label="Попытки ответа">
            <div className={styles.attempts}>
                <Input name={name} value={input} inputMode="numeric"
                    aria-label="Количество попыток ответа" placeholder={limit}
                    aria-description={description} onFocus={start}
                    onBlur={finish} onChange={change} />
                <span>{source}</span>
                <Button type="button" hidden={inherited} onClick={reset}
                    aria-label="Вернуть попытки из вопроса">
                    {resetLabel}
                </Button>
            </div>
        </td>
    )
}
