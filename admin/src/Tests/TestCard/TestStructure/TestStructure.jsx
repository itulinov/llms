import React from "react"
import SectionGroup from './SectionGroup'
import { useStructure } from './useStructure'
import styles from './TestStructure.module.css'

export default function TestStructure({ model }) {
    const { card, questions } = model
    const { root, actions } = useStructure(model)

    return (
        <div className={styles.structure} ref={root}>
            {card.sections.map((section, index) => (
                <SectionGroup key={section.id} section={section} index={index}
                    questions={questions} actions={actions} />
            ))}
        </div>
    )
}
