import React from "react"
import { getTestSummary } from '../../summary'
import SectionGroup from './SectionGroup'
import Summary from './Summary'
import { useStructure } from './useStructure'
import styles from './TestStructure.module.css'

export default function TestStructure({ model, children }) {
    const { card, questions } = model
    const { root, actions } = useStructure(model)
    const { test, sections } = getTestSummary(card, questions)

    return (
        <div className={styles.structure} ref={root}>
            <div>
                <Summary summary={test} />
                {children}
            </div>
            {card.sections.map((section, index) => (
                <SectionGroup key={section.id} section={section} index={index}
                    questions={questions} actions={actions}
                    summary={sections[index]} />
            ))}
        </div>
    )
}
