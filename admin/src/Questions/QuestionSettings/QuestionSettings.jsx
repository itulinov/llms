import React from "react"
import { getQuestionFlagsByType } from '../helpers'
import AttemptSettings from './AttemptSettings'
import FeedbackSettings from './FeedbackSettings'
import styles from './QuestionSettings.module.css'

export default function QuestionSettings({ card, updateData }) {
    const { data } = card
    const { group, labels } = getQuestionFlagsByType(card.type)
    const options = Object.entries(labels)
    const flags = options.map(([name, label]) => {
        const checked = data[group][name]
        return (
            <label key={name} className={styles.flag}>
                <input type="checkbox" name={name} checked={checked}
                    onChange={changeFlag} />
                {label}
            </label>
        )
    })

    function changeFlag(event) {
        const { name, checked } = event.target
        updateData({ [group]: { ...data[group], [name]: checked } })
    }

    return (
        <div className={styles.root}>
            <div className={styles.flags}>{flags}</div>
            <AttemptSettings settings={data.settings} updateData={updateData} />
            <FeedbackSettings data={data} updateData={updateData} />
        </div>
    )
}
