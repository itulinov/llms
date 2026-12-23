import React from "react"
import Button from '../../../../../Button'
import Input from '../../../../../Input'
import { getPlacementPoints } from '../../../../structure'
import styles from './PlacementPoints.module.css'

export default function PlacementPoints({ path, item, question, edit }) {
    const [editing, setEditing] = React.useState(false)
    const { inherited, source, value } = getPlacementPoints(item, question)
    const name = path + '.points'
    const input = editing ? item.points : value
    const start = () => setEditing(true)
    const finish = () => setEditing(false)
    const change = event => edit({ points: event.target.value })
    const reset = () => edit({ points: '' })
    const label = 'Вернуть баллы из вопроса'

    return (
        <>
            <td data-label="Баллы" className={styles.points}>
                <Input name={name} value={input} inputMode="decimal"
                    placeholder={question.default_points} aria-label="Баллы"
                    onFocus={start} onBlur={finish} onChange={change} />
            </td>
            <td data-label="Источник баллов">
                <div>{source}</div>
                <Button type="button" hidden={inherited} onClick={reset}
                    title={label} aria-label={label}>Вернуть</Button>
            </td>
        </>
    )
}
