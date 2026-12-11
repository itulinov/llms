import React from 'react'
import Button from '../Button'
import styles from './Assignments.module.css'
import AssignedPositions from './AssignedPositions'
import { useAssignments } from './useAssignments'
export default function Assignments(props) {
    const { id, onUnauthorized } = props
    const { error, busy, load, state, main, history, offset, setOffset } =
        useAssignments(props)
    return (
        <section className={styles.root}>
            <h2 className={styles.heading}>Должности и история</h2>
            {error && (
                <p role="alert" className={styles.error}>
                    {error}
                </p>
            )}
            <Button disabled={busy} onClick={load}>
                Обновить назначения
            </Button>
            {state && <AssignedPositions state={state} busy={busy} main={main} />}
            <h3>Кадровая история</h3>
            <ul>
                {history.items.map((h) => (
                    <li key={h.id}>
                        #{h.event_seq} · {h.event_type} · Кадровая дата: {h.date}{' '}
                        · Записано: {h.created_at}
                        <br />
                        {h.org_name} / {h.subdivision_name} / {h.position_name}
                    </li>
                ))}
            </ul>
            {!history.items.length && <p>Событий пока нет.</p>}
            <Button
                disabled={!offset || busy}
                onClick={() => setOffset(offset - 25)}>
                Предыдущие события
            </Button>
            <Button
                disabled={offset + 25 >= history.total || busy}
                onClick={() => setOffset(offset + 25)}>
                Следующие события
            </Button>
        </section>
    )
}
