import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import LookupOptions from '../../../EntityLookup/LookupOptions'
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
        employeeSearch,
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
            {employeeSearch && (
                <LookupOptions key={employeeSearch.revision} id="assignment-employee"
                    label="Сотрудник" employee value={employee}
                    onChange={setEmployee} data={employees} />
            )}
            <Button disabled={disabled} onClick={() => assign('assign')}>
                Закрепить
            </Button>
        </>
    )
}
