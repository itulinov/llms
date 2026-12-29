import React from "react"
import Input from '../../../Input'
import styles from './AttemptSettings.module.css'

export default function AttemptSettings({ settings, updateData }) {
    const attemptsHelp = 'При одной попытке ответ сохраняется при переходе. ' +
        'Его можно изменить при возврате к вопросу, если возврат разрешён ' +
        'и время ещё есть. При нескольких попытках каждый принятый ответ ' +
        'по кнопке «Ответить» расходует одну попытку. Пропуск её не расходует.'
    const timeHelp = 'Время общее для всех попыток и отсчитывается с первого ' +
        'открытия вопроса. Оставьте поле пустым, чтобы снять ограничение.'

    function change(event) {
        const { name, value } = event.target
        updateData({ settings: { ...settings, [name]: value } })
    }

    return (
        <div className={styles.root}>
            <div>
                <label>
                    Количество попыток ответа
                    <Input name="max_attempts" type="text" inputMode="numeric"
                        value={settings.max_attempts} onChange={change}
                        aria-required="true" aria-description={attemptsHelp} />
                </label>
                <span className={styles.help}>{attemptsHelp}</span>
            </div>
            <div>
                <label>
                    Ограничение времени ответа в секундах
                    <Input name="time_limit_seconds" type="text"
                        inputMode="numeric" aria-description={timeHelp}
                        value={settings.time_limit_seconds} onChange={change} />
                </label>
                <span className={styles.help}>{timeHelp}</span>
            </div>
        </div>
    )
}
