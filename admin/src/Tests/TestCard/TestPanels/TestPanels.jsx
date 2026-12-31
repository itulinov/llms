import React from "react"
import RelatedAssignments from '../../../TestAssignments/RelatedAssignments'
import RelatedResults from '../../../TestResults/RelatedResults'
import GeneralFields from '../GeneralFields'
import AttemptSettings from '../AttemptSettings'
import DisplaySettings from '../DisplaySettings'
import NavigationSettings from '../NavigationSettings'
import GradingScale from '../GradingScale'
import FeedbackSettings from '../FeedbackSettings'
import Description from '../Description'
import Publications from '../Publications'
import Sections from '../Sections'
import TestPanel from './TestPanel'
import TestStructure from '../TestStructure'
import SavedState from './SavedState'
import styles from './TestPanels.module.css'

export default function TestPanels({ model, sections }) {
    const { card, saved, update, updateData, page } = model
    const hideGeneral = page !== 'general'
    const generalState = !hideGeneral && <SavedState saved={saved} />
    const structureState = page === 'structure' && <SavedState saved={saved} />

    const { assignmentRestriction: restriction, results } = model
    const message = restriction && (
        <p className={styles.restriction}>{restriction}</p>
    )
    const list = saved.id && <RelatedAssignments links={model.assignments} />
    const assignments = page === 'assignments' && <>{message}{list}</>
    const settings = { data: card.data, updateData }
    const fields = { card, update }
    const content = {
        assignments,
        results: page === 'results' && <RelatedResults links={results} />,
        attempts: <AttemptSettings {...fields} updateData={updateData} />,
        display: <DisplaySettings {...settings} />,
        navigation: <NavigationSettings {...settings} />,
        sections: <Sections model={model} />,
        structure: <TestStructure model={model}>{structureState}</TestStructure>,
        scale: <GradingScale model={model} />,
        feedback: <FeedbackSettings {...settings} />,
        description: <Description {...settings} />,
        publications: page === 'publications' && <Publications model={model} />
    }
    const entries = Object.entries(sections)

    return (
        <>
            <div hidden={hideGeneral} data-page="general">
                <GeneralFields {...fields} />
                {generalState}
            </div>
            {entries.map(([id, item]) => (
                <TestPanel key={id} id={id} item={item} model={model}>
                    {content[id]}
                </TestPanel>
            ))}
        </>
    )
}
