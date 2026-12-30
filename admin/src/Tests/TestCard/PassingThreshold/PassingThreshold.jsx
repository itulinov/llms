import React from "react"
import Select from '../../../Select'
import { formatRange } from '../../summary'
import ThresholdValue from './ThresholdValue'
import styles from './PassingThreshold.module.css'

export default function PassingThreshold(props) {
    const { card, update, summary, title, children } = props
    const { data } = card
    const mode = data.passing_mode
    const range = formatRange(summary)
    const warning = summary.thresholdWarning

    function change(event) {
        update('data', { ...data, passing_mode: event.target.value })
    }

    return (
        <fieldset className={styles.group}>
            <legend>{title}</legend>
            <div className={styles.row}>
                <label className={styles.field}>
                    Режим проходного балла
                    <Select name="passing_mode" value={mode} onChange={change}>
                        <option value="none">Без проходного балла</option>
                        <option value="percent">В процентах</option>
                        <option value="points">В баллах</option>
                    </Select>
                </label>
                <ThresholdValue card={card} update={update} />
            </div>
            <div className={styles.hint} aria-live="polite">
                Баллы к выдаче — {range}
                <div className={styles.warning}>{warning}</div>
            </div>
            {children}
        </fieldset>
    )
}
