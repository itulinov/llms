import React from "react"
import CardField from '../../../../RecordCard/CardField'
import { getPassingModes } from '../../../sections'
import styles from './ThresholdValue.module.css'

export default function ThresholdValue({ card, update }) {
    const modes = getPassingModes()
    const mode = card.data.passing_mode
    if (mode === modes.none) {
        return null
    }

    const absolute = mode === modes.points
    const name = absolute ? 'passing_points' : 'passing_percent'
    const label = absolute ? 'Порог в баллах' : 'Проходной балл (%)'

    return (
        <div className={styles.value}>
            <CardField card={card} name={name} update={update} label={label} />
        </div>
    )
}
