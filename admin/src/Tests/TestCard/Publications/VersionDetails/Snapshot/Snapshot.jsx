import React from "react"
import Metric from '../../../TestStructure/Summary/Metric'
import Section from '../Section'
import { getSettingsFields, getVersionFields } from '../helpers'
import styles from './Snapshot.module.css'

export default function Snapshot({ record }) {
    const fields = getVersionFields(record)
    const settings = getSettingsFields(record)
    const navigation = record.settings.navigation

    return (
        <article className={styles.snapshot}>
            <h2>{record.name}</h2>
            <dl>
                {fields.map(([name, value]) => (
                    <Metric key={name} label={name} value={value} />
                ))}
            </dl>
            <details>
                <summary>Настройки прохождения и описание</summary>
                <dl>
                    {settings.map(([name, value]) => (
                        <Metric key={name} label={name} value={value} />
                    ))}
                </dl>
            </details>
            {record.sections.map(section => (
                <Section key={section.id} section={section} parent={navigation} />
            ))}
        </article>
    )
}
