import React from "react"
import { getPassingRule } from '../../../gradingScale'
import PassingThreshold from '../../PassingThreshold'
import styles from './PassingRule.module.css'

export default function PassingRule({ model }) {
    const { card, update, updateData, summary } = model
    const required = card.data.require_all_sections
    const rule = getPassingRule(summary, required)

    function change(event) {
        updateData({ require_all_sections: event.target.checked })
    }

    return (
        <PassingThreshold card={card} update={update}
            summary={summary.test} title="Проходной балл теста">
            <label className={styles.flag}>
                <input type="checkbox" name="require_all_sections"
                    checked={required} onChange={change} />
                Требовать прохождения всех разделов с заданным проходным баллом
            </label>
            <p aria-live="polite">{rule}</p>
        </PassingThreshold>
    )
}
