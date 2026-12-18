import React, { useId } from 'react'
import PositionLink from '../PositionLink'
import styles from '../Assignments.module.css'
import fields from './AssignedPositions.module.css'

export default function AssignedPositions({ state, busy, main, onOpen }) {
    const group = useId()
    return (
        <div className={styles.scroll}>
            <table className={fields.positions} aria-label="Должности">
                <thead>
                    <tr>
                        <th>Основная</th>
                        <th>Должность</th>
                    </tr>
                </thead>
                <tbody>
                    {state.positions.map(p => (
                        <tr key={p.id}>
                            <td>
                                <label>
                                    <input
                                        type="radio"
                                        name={group}
                                        value={p.id}
                                        aria-label={`Основная должность — ${p.name}`}
                                        checked={state.collaborator.main_position_id === p.id}
                                        disabled={busy}
                                        onChange={() => main(p.id)}
                                    />
                                </label>
                            </td>
                            <td title={p.name}>
                                <PositionLink id={p.id} name={p.name} onOpen={onOpen} />
                            </td>
                        </tr>
                    ))}
                    {!state.positions.length && (
                        <tr><td colSpan={2}>Должности не назначены.</td></tr>
                    )}
                </tbody>
            </table>
        </div>
    )
}
