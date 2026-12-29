import React from "react"
import { getQuestionFlagsByType } from '../helpers'
import AttemptSettings from './AttemptSettings'
import FeedbackSettings from './FeedbackSettings'
import Flag from './Flag'
import styles from './QuestionSettings.module.css'

export default function QuestionSettings({ card, updateData }) {
    const { data } = card
    const { group, labels } = getQuestionFlagsByType(card.type)
    const options = Object.entries(labels)
    const values = data[group]

    return (
        <div className={styles.root}>
            <div className={styles.flags}>
                {options.map(([name, label]) => (
                    <Flag key={name} name={name} label={label} group={group}
                        values={values} updateData={updateData} />
                ))}
            </div>
            <AttemptSettings settings={data.settings} updateData={updateData} />
            <FeedbackSettings data={data} updateData={updateData} />
        </div>
    )
}
