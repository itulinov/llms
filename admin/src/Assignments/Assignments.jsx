import React from 'react'
import ListEnd from '../ListEnd'
import CardMessage from '../RecordCard/CardMessage'
import Button from '../Button'
import styles from './Assignments.module.css'
import AssignedPositions from './AssignedPositions'
import { useAssignments } from './useAssignments'

const events = {
    assigned: 'Назначение',
    unassigned: 'Открепление',
    main_set: 'Установлена основная должность',
    main_unset: 'Снята основная должность'
}
const recordedAt = new Intl.DateTimeFormat('ru-RU', {
    day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit'
})

export default function Assignments(props) {
    const { error, busy, load, state, main, history } = useAssignments(props)
    return (
        <section className={styles.root}>
            <div className={styles.header}>
                <h2>Должности</h2>
                <Button type="button" disabled={busy} onClick={() => load()}>
                    Обновить назначения
                </Button>
            </div>
            <CardMessage error={error} />
            {state && <AssignedPositions state={state} busy={busy} main={main} />}
            <h2>Кадровая история</h2>
            <div className={styles.scroll}>
                <table className={styles.history} aria-label="Кадровая история">
                    <thead>
                        <tr>
                            <th>№</th>
                            <th>Событие</th>
                            <th>Дата</th>
                            <th>Должность</th>
                            <th>Подразделение</th>
                            <th>Организация</th>
                            <th>Записано</th>
                        </tr>
                    </thead>
                    <tbody>
                        {history.items.map(h => (
                            <tr key={h.id}>
                                <td>{h.event_seq}</td>
                                <td>{events[h.event_type] ?? h.event_type}</td>
                                <td>{h.date.split('-').reverse().join('.')}</td>
                                <td title={h.position_name}>{h.position_name || '—'}</td>
                                <td title={h.subdivision_name}>{h.subdivision_name || '—'}</td>
                                <td title={h.org_name}>{h.org_name || '—'}</td>
                                <td>{recordedAt.format(new Date(h.created_at)).replace(',', '')}</td>
                            </tr>
                        ))}
                        {!history.busy && !history.error && !history.items.length && (
                            <tr><td colSpan={7}>Событий пока нет.</td></tr>
                        )}
                    </tbody>
                </table>
            </div>
            <ListEnd list={history} inCard />
        </section>
    )
}
