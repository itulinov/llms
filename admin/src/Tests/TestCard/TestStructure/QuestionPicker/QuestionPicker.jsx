import React from "react"
import Button from '../../../../Button'
import Input from '../../../../Input'
import ListEnd from '../../../../ListEnd'
import QuestionOption from './QuestionOption'
import { useQuestionPicker } from './useQuestionPicker'
import styles from './QuestionPicker.module.css'

export default function QuestionPicker(props) {
    const picker = useQuestionPicker(props)
    const { dialog, search, q, change, list, options } = picker
    const { choices, exchange, apply, cancel } = picker
    const { single, selected } = choices
    const title = single ? 'Замена вопроса' : 'Выбор вопросов'
    const count = selected.length
    const disabled = count === 0
    const action = single ? 'Заменить' : 'Добавить'
    const confirm = exchange ? 'Обменять' : action
    const summary = single ? selected[0]?.title : 'Выбрано — ' + count
    const hideEmpty = list.busy || Boolean(list.error) ||
        list.offset < list.total || options.length > 0

    return (
        <dialog ref={dialog} className={styles.picker} aria-label={title}
            onCancel={cancel}>
            <header>
                <strong>{title}</strong>
                <Button type="button" onClick={cancel}
                    aria-label="Закрыть окно выбора">×</Button>
            </header>
            <label className={styles.search}>
                <Input ref={search} aria-label="Поиск вопросов"
                    placeholder="Поиск вопросов" value={q} onChange={change} />
            </label>
            <div className={styles.results} data-list-scroll key={q}>
                {options.map(option => (
                    <QuestionOption key={option.id} option={option}
                        {...choices} />
                ))}
                <p hidden={hideEmpty}>Нет доступных вопросов</p>
                <ListEnd list={list} />
            </div>
            <footer>
                <span aria-live="polite">{summary}</span>
                <Button type="button" onClick={cancel}>Отмена</Button>
                <Button type="button" onClick={apply} disabled={disabled}>
                    {confirm}
                </Button>
            </footer>
        </dialog>
    )
}
