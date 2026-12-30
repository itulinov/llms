import React from "react"
import Button from '../../Button'
import Input from '../../Input'
import ListEnd from '../../ListEnd'
import RecipientOption from './RecipientOption'
import { useRecipientPicker } from './useRecipientPicker'
import styles from './RecipientPicker.module.css'

export default function RecipientPicker(props) {
    const model = useRecipientPicker(props)
    const { dialog, search, q, change, data, options } = model
    const { checked, toggle, apply, cancel } = model
    const title = props.group.label
    const searchLabel = 'Поиск: ' + title
    const hideEmpty = data.busy || Boolean(data.error) || options.length > 0

    return (
        <dialog ref={dialog} className={styles.picker}
            aria-label={title} onCancel={cancel}>
            <header>
                <strong>{title}</strong>
                <Button type="button" onClick={cancel}
                    aria-label="Закрыть окно выбора">×</Button>
            </header>
            <label className={styles.search}>
                <Input ref={search} aria-label={searchLabel}
                    placeholder="Поиск" value={q} onChange={change} />
            </label>
            <div className={styles.results} data-list-scroll key={q}>
                {options.map(option => (
                    <RecipientOption key={option.id} option={option}
                        checked={checked} toggle={toggle} />
                ))}
                <p hidden={hideEmpty}>Ничего не найдено</p>
                <ListEnd list={data} />
            </div>
            <footer>
                <span aria-live="polite">Выбрано — {checked.size}</span>
                <Button type="button" onClick={cancel}>Отмена</Button>
                <Button type="button" onClick={apply}>Применить</Button>
            </footer>
        </dialog>
    )
}
