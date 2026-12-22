import React from "react"
import { getDeadlinePolicies } from '../../../helpers'
import styles from './DeadlinePolicy.module.css'

export default function DeadlinePolicy({ value, updateData }) {
    const policies = getDeadlinePolicies()
    const hard = value === policies.hard
    const soft = value === policies.soft
    const full = value === policies.require_full_time

    function change(event) {
        updateData({ deadline_policy: event.target.value })
    }

    return (
        <fieldset>
            <legend>Политика времени</legend>
            <label className={styles.option}>
                <input type="radio" name="deadline_policy" value={policies.hard}
                    checked={hard} onChange={change} />
                Завершить тест по ближайшему ограничению — таймеру
                или сроку прохождения
            </label>
            <label className={styles.option}>
                <input type="radio" name="deadline_policy" value={policies.soft}
                    checked={soft} onChange={change} />
                После запуска ограничить время только таймером теста
            </label>
            <label className={styles.option}>
                <input type="radio" name="deadline_policy"
                    value={policies.require_full_time}
                    checked={full} onChange={change} />
                Разрешать запуск, только если до конца срока остаётся
                не меньше времени, чем отведено на тест
            </label>
            <p className={styles.hint} hidden={hard}>
                Если задан срок прохождения, укажите длительность теста
                на вкладке «Общие сведения».
            </p>
        </fieldset>
    )
}
