import React from "react"
import GeneralFields from '../GeneralFields'
import DisplaySettings from '../DisplaySettings'
import GradingScale from '../GradingScale'
import Description from '../Description'
import Publications from '../Publications'
import Sections from '../Sections'
import SectionSettings from '../SectionSettings'
import TestStructure from '../TestStructure'
import SavedState from './SavedState'
import styles from './TestPanels.module.css'

export default function TestPanels({ model, sections }) {
    const { card, saved, update, page, editSection } = model
    const hideGeneral = page !== 'general'
    const state = <SavedState saved={saved} />
    const generalState = hideGeneral ? null : state
    const structureState = page === 'structure' ? state : null

    function updateData(changes) {
        update('data', { ...card.data, ...changes })
    }

    const settings = { data: card.data, updateData }
    const content = {
        display: <DisplaySettings {...settings} />,
        sections: <Sections model={model} />,
        structure: <TestStructure model={model}>{structureState}</TestStructure>,
        scale: <GradingScale {...settings} />,
        description: <Description {...settings} />,
        publications: page === 'publications' && <Publications model={model} />
    }
    const parent = card.data.navigation
    for (const section of card.sections) {
        content[section.id] = (
            <SectionSettings section={section} parent={parent}
                editSection={editSection} />
        )
    }
    const entries = Object.entries(sections)
    const panels = entries.map(([id, item]) => {
        const hidden = page !== id
        return (
            <div key={id} hidden={hidden} data-page={id} tabIndex={-1}>
                <h2 className={styles.title}>{item.label}</h2>
                {content[id]}
            </div>
        )
    })

    return (
        <>
            <div hidden={hideGeneral} data-page="general">
                <GeneralFields card={card} update={update} />
                {generalState}
            </div>
            {panels}
        </>
    )
}
