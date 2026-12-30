import React from "react"
import Button from '../../../../Button'
import { getSectionName } from '../../../sections'
import PlacementRow from '../PlacementRow'
import Summary from '../Summary'
import styles from './SectionGroup.module.css'

export default function SectionGroup(props) {
    const { section, index, questions, actions } = props
    const { id, items } = section
    const name = getSectionName(section)
    const position = index + 1
    const empty = !items.length
    const filled = !empty
    const prefix = 'sections[' + index + '].items'
    const context = { section, questions, actions, prefix }
    const add = event => actions.openPicker(id, event.currentTarget)

    return (
        <section className={styles.group} aria-label={name}>
            <div className={styles.heading}>
                <h3>{position}. {name}</h3>
                <Button type="button" onClick={add} data-add={id}>
                    + Добавить вопросы
                </Button>
            </div>
            <Summary summary={props.summary} />
            <p hidden={filled}>В разделе пока нет вопросов.</p>
            <table hidden={empty} aria-label={name}>
                <thead>
                    <tr>
                        <th>Порядок</th>
                        <th>Код</th>
                        <th>Заголовок</th>
                        <th>Тип вопроса</th>
                        <th>Баллы</th>
                        <th>Источник баллов</th>
                        <th>Попытки ответа</th>
                        <th>Обязательный</th>
                        <th>Статус</th>
                        <th>Действия</th>
                    </tr>
                </thead>
                <tbody>
                    {items.map((item, index) => (
                        <PlacementRow key={item.id} item={item}
                            index={index} {...context} />
                    ))}
                </tbody>
            </table>
        </section>
    )
}
