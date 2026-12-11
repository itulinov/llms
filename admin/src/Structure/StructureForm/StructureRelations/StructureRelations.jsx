import React from 'react'
import EntityLookup from '../../../EntityLookup'
import styles from './StructureRelations.module.css'

export default function StructureRelations({ type, value, onChange }) {
    const subdivision = type === 'subdivisions'
    const position = type === 'positions'
    if (!subdivision && !position) {
        return null
    }

    const field = subdivision ? 'parent_id' : 'subdivision_id'
    const label = subdivision ? 'Родитель' : 'Подразделение'
    const existing = Boolean(value.id)
    const path = 'subdivisions?org_id=' + value.org_id

    function changeOrg(org_id) {
        onChange({ org_id, [field]: null })
    }
    function changeSubdivision(id) {
        onChange({ [field]: id })
    }

    const lookup =
        value.org_id && (subdivision || !existing) ? (
            <EntityLookup
                label={label}
                path={path}
                value={value[field]}
                onChange={changeSubdivision}
            />
        ) : null
    const note =
        position && existing ? (
            <p>Подразделение закреплено при создании.</p>
        ) : null

    return (
        <div className={styles.root}>
            <EntityLookup
                label="Организация"
                path="orgs"
                value={value.org_id}
                disabled={existing}
                onChange={changeOrg}
            />
            {lookup}
            {note}
        </div>
    )
}
