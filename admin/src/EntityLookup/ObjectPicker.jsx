import React, { useLayoutEffect, useRef, useState } from 'react'
import Button from '../Button'
import Input from '../Input'
import ListEnd from '../ListEnd'
import { useEntityLookup } from './useEntityLookup'
import styles from './ObjectPicker.module.css'

const empty = { id: null, name: null }

export default function ObjectPicker({ label, path, value, statusLabels, onChoose, onClose }) {
    const dialog = useRef(null)
    const search = useRef(null)
    const body = useRef(null)
    const { q, setQ, data, selected } = useEntityLookup({ path, value })
    const [choice, setChoice] = useState(value || null)
    const rows = [...data.items]
    if (!q) {
        if (selected && !rows.some(item => item.id === value)) rows.unshift(selected)
        rows.unshift(empty)
    }
    const index = rows.findIndex(item => item.id === choice)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        search.current.focus()
        return () => node.close()
    }, [])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        onClose()
    }

    function navigate(event) {
        if (event.isComposing || event.target.closest('button')) return
        if (event.key === 'Enter') {
            event.preventDefault()
            const item = rows[index] ?? (q ? rows[0] : null)
            if (item) onChoose(item)
            return
        }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
        event.preventDefault()
        if (!rows.length) return
        const next = event.key === 'ArrowDown'
            ? Math.min(index + 1, rows.length - 1)
            : Math.max(index - 1, 0)
        setChoice(rows[next].id)
        body.current.rows[next].focus()
    }

    return (
        <dialog ref={dialog} className={styles.picker} aria-label="Выбор объекта"
            onCancel={cancel} onKeyDown={navigate}>
            <header>
                <strong>Выбор объекта</strong>
                <Button type="button" aria-label="Закрыть окно выбора" onClick={cancel}>×</Button>
            </header>
            <label className={styles.search}>
                <Input ref={search} aria-label={'Поиск: ' + label} placeholder="Поиск"
                    value={q} onChange={event => {
                        setQ(event.target.value)
                        setChoice(value || null)
                    }} />
                <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24"
                    fill="none" stroke="currentColor" strokeWidth="2">
                    <circle cx="10" cy="10" r="7" />
                    <path d="M15 15l6 6" />
                </svg>
            </label>
            <div className={styles.results} data-list-scroll key={q}>
                <table role="grid" aria-label={label}>
                    <thead><tr><th>Название</th><th>Статус</th></tr></thead>
                    <tbody ref={body}>
                        {rows.map((item, i) => (
                            <tr key={item.id ?? 'empty'} aria-selected={i === index}
                                tabIndex={i === Math.max(index, 0) ? 0 : -1}
                                onFocus={() => setChoice(item.id)}
                                onClick={() => setChoice(item.id)}
                                onDoubleClick={() => onChoose(item)}>
                                <td>{item.name ?? 'Не выбрано'}</td>
                                <td>{statusLabels[item.status]}</td>
                            </tr>
                        ))}
                    </tbody>
                </table>
                {!data.busy && !data.error && !data.items.length &&
                    <p role="status">Ничего не найдено</p>}
                <ListEnd list={data} />
            </div>
            <footer>
                <Button type="button" onClick={cancel}>Отмена</Button>
                <Button type="button" disabled={index < 0}
                    onClick={() => onChoose(rows[index])}>Применить</Button>
            </footer>
        </dialog>
    )
}
