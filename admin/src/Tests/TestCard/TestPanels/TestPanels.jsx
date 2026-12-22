import React from "react"
import GeneralFields from '../GeneralFields'
import DisplaySettings from '../DisplaySettings'
import Description from '../Description'
import styles from './TestPanels.module.css'

export default function TestPanels({ model, sections }) {
    const { card, saved, update, page } = model
    const hideGeneral = page !== 'general'

    function updateData(changes) {
        update('data', { ...card.data, ...changes })
    }

    const settings = { data: card.data, updateData }
    const content = {
        display: <DisplaySettings {...settings} />,
        description: <Description {...settings} />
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
                <GeneralFields card={card} saved={saved} update={update} />
            </div>
            {panels}
        </>
    )
}
