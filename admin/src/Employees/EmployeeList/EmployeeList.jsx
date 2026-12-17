import ListEnd from '../../ListEnd'
import React from 'react'
import Button from '../../Button'
import EmployeeFilters from './EmployeeFilters'
import styles from './EmployeeList.module.css'

export default function EmployeeList({ model }) {
    const { busy, open, list, setVersion } = model
    const { total, items } = list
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
            {!list.busy && !list.error && !items.length && <p>Сотрудников не найдено.</p>}
            <ListEnd list={list} />
            <Button disabled={busy} onClick={() => setVersion((v) => v + 1)}>
                Обновить список
            </Button>
        </div>
    )
}
