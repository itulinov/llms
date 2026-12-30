import React from "react"
import Button from '../../../../Button'
import {
    getQuestionStatusLabels,
    getQuestionTypeLabels
} from '../../../../Questions/helpers'
import PlacementActions from './PlacementActions'
import PlacementAttempts from './PlacementAttempts'
import PlacementPoints from './PlacementPoints'
import styles from './PlacementRow.module.css'

export default function PlacementRow(props) {
    const { section, item, questions, index, actions, prefix } = props
    const question = questions[item.question_id]
    const { title, code } = question
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    const type = types[question.type]
    const status = statuses[question.status]
    const label = code || '—'
    const path = prefix + '[' + index + ']'
    const link = path + '.question_id'
    const required = path + '.is_required'
    const open = event => actions.openQuestion(item, event.currentTarget)
    const edit = changes => actions.edit(section, item.id, changes)
    const toggle = event => edit({ is_required: event.target.checked })
    const position = index + 1

    return (
        <tr className={styles.row}>
            <td data-label="Порядок">{position}</td>
            <td data-label="Код">{label}</td>
            <td data-label="Заголовок">
                <Button type="button" onClick={open} name={link}
                    data-placement={item.id}>{title}</Button>
            </td>
            <td data-label="Тип вопроса">{type}</td>
            <PlacementPoints path={path} edit={edit} item={item}
                question={question} />
            <PlacementAttempts path={path} edit={edit} item={item}
                question={question} />
            <td data-label="Обязательный">
                <input type="checkbox" name={required} checked={item.is_required}
                    aria-label="Обязательный" onChange={toggle} />
            </td>
            <td data-label="Статус">{status}</td>
            <td><PlacementActions {...props} question={question} /></td>
        </tr>
    )
}
