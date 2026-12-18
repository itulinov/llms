import React from 'react'
import Button from '../../Button'
import styles from '../Assignments.module.css'
import fields from './AssignedPositions.module.css'

export default function AssignedPositions({ state, busy, main }) {
    return (
        <div className={styles.scroll}>
            <table className={fields.positions} aria-label="Должности">
                <thead>
                    <tr>
                        <th>Должность</th>
                        <th>Основная</th>
                        <th>Действие</th>
                    </tr>
                </thead>
                <tbody>
                    {state.positions.map(p => {
                        const primary = state.collaborator.main_position_id === p.id
                        return (
                            <tr key={p.id}>
                                <td title={p.name}>{p.name}</td>
                                <td>{primary ? 'Да' : ''}</td>
                                <td>
                                    <Button type="button" disabled={busy}
                                        onClick={() => main(primary ? null : p.id)}>
                                        {primary ? 'Снять основную' : 'Сделать основной'}
                                    </Button>
                                </td>
                            </tr>
                        )
                    })}
                    {!state.positions.length && (
                        <tr><td colSpan={3}>Должности не назначены.</td></tr>
                    )}
                </tbody>
            </table>
        </div>
    )
}
