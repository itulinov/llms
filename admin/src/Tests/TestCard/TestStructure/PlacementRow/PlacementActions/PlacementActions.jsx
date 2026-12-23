import React from "react"
import Button from '../../../../../Button'
import Select from '../../../../../Select'
import styles from './PlacementActions.module.css'

export default function PlacementActions(props) {
    const { section, item, index, actions, question } = props
    const { id } = item
    const first = index === 0
    const last = index === section.items.length - 1
    const up = () => actions.move({ section, id, offset: -1 })
    const down = () => actions.move({ section, id, offset: 1 })
    const remove = () => actions.edit(section, id, null)

    function replace(event) {
        actions.openPicker(section.id, event.currentTarget, question)
    }

    function transfer(event) {
        actions.move({ section, id, targetId: event.target.value })
    }

    const targets = actions.destinations.filter(row => row.id !== section.id)
    const single = !targets.length
    const options = targets.map(row => (
        <option key={row.id} value={row.id}>{row.label}</option>
    ))

    return (
        <div className={styles.actions}>
            <Button type="button" disabled={first} onClick={up}
                aria-label="Переместить выше">↑</Button>
            <Button type="button" disabled={last} onClick={down}
                aria-label="Переместить ниже">↓</Button>
            <Select aria-label="Перенести в раздел" value="" hidden={single}
                onChange={transfer}>
                <option value="" disabled>В раздел</option>
                {options}
            </Select>
            <Button type="button" onClick={replace}>Заменить</Button>
            <Button type="button" onClick={remove}>Удалить</Button>
        </div>
    )
}
