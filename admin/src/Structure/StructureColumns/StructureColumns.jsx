import React from 'react'
import Button from '../../Button'
import OrganizationList from '../OrganizationList'
import SubdivisionList from '../SubdivisionList'
import PositionList from '../PositionList'
import StructureEditor from '../StructureEditor'
import styles from './StructureColumns.module.css'

export default function StructureColumns({ model }) {
    const { editor, org, sub, leave, setEditor, setDirty } = model
    const step = editor || sub ? 'content' : org ? 'subdivisions' : 'orgs'

    function closeEditor() {
        if (leave()) {
            setEditor(null)
            setDirty(false)
        }
    }

    const subdivisions = org ? <SubdivisionList model={model} /> : null
    const positions = sub ? <PositionList model={model} /> : null
    const back = editor ? (
        <Button onClick={closeEditor}>Назад к структуре</Button>
    ) : null

    return (
        <div className={styles.columns} data-step={step}>
            <OrganizationList model={model} />
            {subdivisions}
            <section>
                {positions}
                {back}
                <StructureEditor model={model} />
            </section>
        </div>
    )
}
