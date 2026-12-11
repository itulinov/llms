import React from 'react'
import Button from '../../Button'
import styles from './AssignedPositions.module.css'

export default function AssignedPositions({ state, busy, main }) {
    return (
        <>
            <ul className={styles.root}>
                {state.positions.map((p) => (
                    <li key={p.id}>
                        {p.name}{' '}
                        {state.collaborator.main_position_id === p.id ? (
                            '(основная)'
                        ) : (
                            <Button disabled={busy} onClick={() => main(p.id)}>
                                Сделать основной
                            </Button>
                        )}
                    </li>
                ))}
            </ul>
            <Button
                disabled={busy || !state.collaborator.main_position_id}
                onClick={() => main(null)}>
                Снять основную
            </Button>
        </>
    )
}
