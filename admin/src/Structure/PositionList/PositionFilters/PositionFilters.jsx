import React from 'react'
import Select from '../../../Select'
import styles from './PositionFilters.module.css'

export default function PositionFilters({ model }) {
    const { occupancy, status, setOccupancy, setStatus, setOffset } = model

    return (
        <>
            <label className={styles.label}>
                Занятость
                <Select
                    value={occupancy}
                    onChange={(e) => {
                        setOccupancy(e.target.value)
                        setOffset(0)
                    }}>
                    <option value="all">Все</option>
                    <option value="vacant">Вакантные</option>
                    <option value="occupied">Занятые</option>
                </Select>
            </label>
            <label className={styles.label}>
                Статус должности
                <Select
                    value={status}
                    onChange={(e) => {
                        setStatus(e.target.value)
                        setOffset(0)
                    }}>
                    <option value="">Все</option>
                    {['active', 'plan', 'project', 'close', 'cancel'].map((s) => (
                        <option key={s}>{s}</option>
                    ))}
                </Select>
            </label>
        </>
    )
}
