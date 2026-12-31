import React from "react"
import Button from '../../../Button'
import { getAssignmentActions, getAssignmentStatuses } from '../../helpers'
import styles from './AssignmentActions.module.css'

export default function AssignmentActions({ model, onOpen }) {
    const { busy, allowed, pending, relatedId, begin, retry } = model
    const button = { className: styles.action, type: 'button', disabled: busy }
    if (pending && !busy) {
        return <Button {...button} onClick={retry}>Повторить запрос</Button>
    }
    const related = event => {
        onOpen('test-assignments', relatedId, event.currentTarget)
    }
    const link = relatedId && (
        <Button {...button} onClick={related}>Открыть назначение</Button>
    )
    if (model.conflict) {
        return (
            <Button {...button} onClick={model.requestReload}>
                Загрузить актуальную карточку
            </Button>
        )
    }
    const statuses = getAssignmentStatuses()
    const completed = model.saved.status === statuses.completed
    const openResult = event => {
        onOpen('test-results', model.saved.id, event.currentTarget)
    }
    const result = completed && (
        <Button {...button} onClick={openResult} aria-haspopup="dialog">
            Открыть результат
        </Button>
    )
    const actions = getAssignmentActions()
    const commands = [
        [actions.extend, 'Продлить'],
        [actions.cancel, 'Отменить назначение'],
        [actions.reassign, 'Назначить повторно']
    ]
    const available = commands.filter(([action]) => allowed[action])
    const items = available.map(([action, label]) => {
        const open = event => begin(action, event.currentTarget)
        return (
            <Button key={action} {...button} onClick={open}
                aria-haspopup="dialog">
                {label}
            </Button>
        )
    })

    return (
        <>
            {result}
            {items}
            {link}
        </>
    )
}
