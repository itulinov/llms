import React from "react"
import Metric from '../../../TestStructure/Summary/Metric'
import Question from '../Question'
import { getSectionFields } from '../helpers'
import styles from './Section.module.css'

export default function Section({ section, parent }) {
    const fields = getSectionFields(section, parent)

    return (
        <section className={styles.section}>
            <h3>{section.name}</h3>
            <dl>
                {fields.map(([name, value]) => (
                    <Metric key={name} label={name} value={value} />
                ))}
            </dl>
            <ol>
                {section.items.map(item => (
                    <Question key={item.id} item={item} />
                ))}
            </ol>
        </section>
    )
}
