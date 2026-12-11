import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import Select from '../../../Select'
import styles from './EmployeePicker.module.css'

export default function EmployeePicker({ model }) {
    const {
        busy,
        dirty,
        assign,
        employeeQuery,
        setEmployeeQuery,
        search,
        employee,
        setEmployee,
        employees
    } = model
    const disabled = busy || dirty || !employee
    return (
        <>
            <label className={styles.label}>
                Поиск сотрудника
                <Input
                    value={employeeQuery}
                    onChange={(e) => setEmployeeQuery(e.target.value)}
                />
            </label>
            <Button disabled={busy} onClick={search}>
                Найти сотрудника
            </Button>
            <label className={styles.label} htmlFor="assignment-employee">
                Сотрудник
            </label>
            <Select
                className={styles.select}
                id="assignment-employee"
                value={employee}
                onChange={(e) => setEmployee(e.target.value)}>
                <option value="">Выберите сотрудника</option>
                {employees.map((c) => (
                    <option key={c.id} value={c.id}>
                        {c.fullname} · {c.code}
                    </option>
                ))}
            </Select>
            <Button disabled={disabled} onClick={() => assign('assign')}>
                Закрепить
            </Button>
        </>
    )
}
