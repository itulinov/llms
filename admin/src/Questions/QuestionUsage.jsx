import React from "react"
import ListEnd from '../ListEnd'
import { useQuestionUsage } from './useQuestionUsage'
import { getQuestionStatusLabels, getUsageMessage } from './helpers'
import UsageRow from './UsageRow'
import styles from './QuestionUsage.module.css'

export default function QuestionUsage(props) {
    const { id } = props.record
    const { list, open, summary } = useQuestionUsage(props)
    const message = getUsageMessage(id, list)
    if (!id) {
        return <p className={styles.message}>{message}</p>
    }

    const labels = getQuestionStatusLabels()
    const statuses = { ...labels, closed: 'Закрытый' }
    const empty = list.items.length === 0
    const hideMessage = !message

    return (
        <>
            <p className={styles.message} ref={summary} tabIndex={-1}
                hidden={hideMessage}>{message}</p>
            <div className={styles.scroll} data-list-scroll>
                <table aria-label="Используется в тестах" hidden={empty}>
                    <thead>
                        <tr>
                            <th>Код</th>
                            <th>Тест</th>
                            <th>Раздел</th>
                            <th className={styles.points}>Баллы</th>
                            <th>Источник</th>
                            <th>Статус</th>
                        </tr>
                    </thead>
                    <tbody>
                        {list.items.map(item => (
                            <UsageRow key={item.id} item={item}
                                statuses={statuses} open={open} />
                        ))}
                    </tbody>
                </table>
                <ListEnd list={list} inCard />
            </div>
        </>
    )
}
