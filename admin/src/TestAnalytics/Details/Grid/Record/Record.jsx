import React from "react"
import Button from '../../../../Button'
import { handleRowKey } from '../../../Reports/helpers'
import styles from './Record.module.css'

export default function Record({ row, actions }) {
    const { id, key, links, description, value, recipient, member } = row
    const { selected, select, openRecord, openParticipant } = actions
    const current = key === selected
    const choose = () => select(key)
    const assignments = () => openParticipant(recipient)
    const hideMember = !member

    function open(event, link) {
        event.stopPropagation()
        choose()
        openRecord(link.entity, link.id, event, link.initialResult)
    }

    function activate(event) {
        if (event.target.closest('button')) {
            return
        }
        open(event, links[0])
    }

    const press = event => handleRowKey(event, () => activate(event))
    const buttons = links.map(link => {
        const click = event => open(event, link)
        return (
            <Button type="button" key={link.label} title={link.id}
                aria-haspopup="dialog" onClick={click}>{link.label}</Button>
        )
    })

    return (
        <tr className={styles.row} aria-current={current} tabIndex="0"
            onClick={choose} onDoubleClick={activate} onKeyDown={press}>
            <th scope="row">
                {id}
                <small>{description}</small>
            </th>
            <td>{value}</td>
            <td>
                <div className={styles.links}>
                    <Button type="button" hidden={hideMember}
                        onClick={assignments}>Назначения сотрудника</Button>
                    {buttons}
                </div>
            </td>
        </tr>
    )
}
