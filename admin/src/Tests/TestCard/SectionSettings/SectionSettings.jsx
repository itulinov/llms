import React from "react"
import CardField from '../../../RecordCard/CardField'
import PassingThreshold from '../PassingThreshold'
import Selection from './Selection'
import Navigation from './Navigation'
import styles from './SectionSettings.module.css'

export default function SectionSettings({ item, model }) {
    const { section, index } = item
    const { card, editSection, summary } = model
    const parent = card.data.navigation

    function update(name, value) {
        editSection(section.id, { [name]: value })
    }

    function changeInstructions(event) {
        const instructions = event.target.value
        update('data', { ...section.data, instructions })
    }

    function changeNavigation(navigation) {
        update('data', { ...section.data, navigation })
    }

    const fields = { card: section, update }

    return (
        <div className={styles.settings}>
            <div className={styles.group}>
                <CardField {...fields} name="code" label="Код" />
                <CardField {...fields} name="name"
                    label="Название" wide required />
                <CardField {...fields} name="time_limit_minutes"
                    label="Длительность (мин.)" />
            </div>
            <Selection section={section} update={update} />
            <PassingThreshold {...fields} summary={summary.sections[index]}
                title="Проходной балл раздела" />
            <Navigation parent={parent} overrides={section.data.navigation}
                update={changeNavigation} />
            <label className={styles.instructions}>
                Инструкция перед началом раздела
                <textarea rows={5} name="instructions"
                    value={section.data.instructions}
                    onChange={changeInstructions} />
            </label>
        </div>
    )
}
