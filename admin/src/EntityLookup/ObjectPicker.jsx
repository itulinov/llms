import React from "react"
import Button from '../Button'
import Input from '../Input'
import ListEnd from '../ListEnd'
import PickerRow from './PickerRow'
import { useObjectPicker } from './useObjectPicker'
import styles from './ObjectPicker.module.css'
export default function ObjectPicker(props) {
    const { label, columns, lookup } = props
    const model = useObjectPicker(props)
    const { dialog, search, body, data, options, q, change, navigate } = model
    const { cancel, apply, disabled } = model
    const hideEmpty = data.busy || Boolean(data.error) || options.length > 0
    const searchLabel = 'Поиск: ' + label
    const filter = lookup?.searchable === false ? (
        <strong className={styles.caption} ref={search} tabIndex={-1}>
            {label}
        </strong>
    ) : (
        <label className={styles.search}>
            <Input ref={search} aria-label={searchLabel} placeholder="Поиск"
                value={q} onChange={change} />
            <svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24"
                fill="none" stroke="currentColor" strokeWidth="2">
                <circle cx="10" cy="10" r="7" />
                <path d="M15 15l6 6" />
            </svg>
        </label>
    )
    const titles = columns.map(([title]) => <th key={title}>{title}</th>)
    const close = { type: 'button', onClick: cancel }
    return (
        <dialog ref={dialog} className={styles.picker} aria-label="Выбор объекта"
            onCancel={cancel} onKeyDown={navigate}>
            <header>
                <strong>Выбор объекта</strong>
                <Button {...close} aria-label="Закрыть окно выбора">×</Button>
            </header>
            {filter}
            <div className={styles.results} data-list-scroll key={q}>
                <table role="grid" aria-label={label}>
                    <thead><tr>{titles}</tr></thead>
                    <tbody ref={body}>
                        {options.map(option => (
                            <PickerRow key={option.item.id}
                                option={option} columns={columns} />
                        ))}
                    </tbody>
                </table>
                <p role="status" hidden={hideEmpty}>Ничего не найдено</p>
                <ListEnd list={data} />
            </div>
            <footer>
                <Button {...close}>Отмена</Button>
                <Button type="button" disabled={disabled}
                    onClick={apply}>Применить</Button>
            </footer>
        </dialog>
    )
}
