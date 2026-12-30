import React from "react"
import GeneralFields from '../GeneralFields'
import AttemptSettings from '../AttemptSettings'
import DisplaySettings from '../DisplaySettings'
import NavigationSettings from '../NavigationSettings'
import GradingScale from '../GradingScale'
import FeedbackSettings from '../FeedbackSettings'
import Description from '../Description'
import Publications from '../Publications'
import Sections from '../Sections'
import SectionSettings from '../SectionSettings'
import TestStructure from '../TestStructure'
import SavedState from './SavedState'
import styles from './TestPanels.module.css'

export default function TestPanels({ model, sections }) {
    const { card, saved, update, updateData, page, editSection } = model
    const hideGeneral = page !== 'general'
    const state = <SavedState saved={saved} />
    const generalState = hideGeneral ? null : state
    const structureState = page === 'structure' ? state : null

    const settings = { data: card.data, updateData }
    const fields = { card, update }
    const content = {
        attempts: <AttemptSettings {...fields} updateData={updateData} />,
        display: <DisplaySettings {...settings} />,
        navigation: <NavigationSettings {...settings} />,
        sections: <Sections model={model} />,
        structure: <TestStructure model={model}>{structureState}</TestStructure>,
        scale: <GradingScale {...settings} />,
        feedback: <FeedbackSettings {...settings} />,
        description: <Description {...settings} />,
        publications: page === 'publications' && <Publications model={model} />
    }
    const options = { parent: card.data.navigation, editSection }
    const entries = Object.entries(sections)
    const panels = entries.map(([id, item]) => {
        const hidden = page !== id
        const panel = item.nested
            ? <SectionSettings section={item.section} {...options} />
            : content[id]
        return (
            <div key={id} hidden={hidden} data-page={id} tabIndex={-1}>
                <h2 className={styles.title}>{item.label}</h2>
                {panel}
            </div>
        )
    })

    return (
        <>
            <div hidden={hideGeneral} data-page="general">
                <GeneralFields {...fields} />
                {generalState}
            </div>
            {panels}
        </>
    )
}
