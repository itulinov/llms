import React from 'react'
import Button from '../../Button'
import EmployeeFilters from './EmployeeFilters'
import styles from './EmployeeList.module.css'

export default function EmployeeList({ model }) {
    const { setOffset, busy, open, total, items, offset, setVersion } = model
    return (
        <div className={styles.root}>
            <EmployeeFilters model={model} />
            <Button disabled={busy} onClick={() => open(null)}>
                Создать сотрудника
            </Button>
            <p>Всего: {total}</p>
            <ul>
                {items.map((x) => (
                    <li key={x.id}>
                        <Button onClick={() => open(x.id)}>{x.fullname}</Button>{' '}
                        {x.email} {x.is_dismiss ? 'Уволен' : ''}
                    </li>
                ))}
            </ul>
            {!busy && !items.length && <p>Сотрудников не найдено.</p>}
            <Button
                disabled={!offset || busy}
                onClick={() => setOffset(offset - 25)}>
                Назад
            </Button>
            <Button
                disabled={offset + 25 >= total || busy}
                onClick={() => setOffset(offset + 25)}>
                Далее
            </Button>
            <Button disabled={busy} onClick={() => setVersion((v) => v + 1)}>
                Обновить список
            </Button>
        </div>
    )
}
