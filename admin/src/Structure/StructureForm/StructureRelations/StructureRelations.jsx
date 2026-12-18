import React, { useEffect, useState } from 'react'
import { structureApi } from '../../../structure-api'
import CardMessage from '../../../RecordCard/CardMessage'
import RelationField from '../../../RecordCard/RelationField'
import EntityLookup from '../../../EntityLookup'
import styles from './StructureRelations.module.css'

export default function StructureRelations({ hints, type, value, onChange, onOpenRelated }) {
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
                hint={hints?.subdivision}
                label={label}
                path={path}
                value={value[field]}
                onChange={changeSubdivision}
            />
        ) : null
    if (existing) {
        return (
            <div className={styles.root}>
                <FixedRelations
                    orgId={value.org_id}
                    subdivisionId={position ? value.subdivision_id : null}
                    onOpenRelated={onOpenRelated}
                />
                {lookup}
            </div>
        )
    }

    return (
        <div className={styles.root}>
            <EntityLookup
                hint={hints?.org}
                label="Организация"
                path="orgs"
                value={value.org_id}
                onChange={changeOrg}
            />
            {lookup}
        </div>
    )
}

function FixedRelations({ orgId, subdivisionId, onOpenRelated }) {
    const [org, setOrg] = useState(null)
    const [subdivision, setSubdivision] = useState(null)
    const [revision, setRevision] = useState(0)
    const [error, setError] = useState('')

    function open(entity, id, origin) {
        onOpenRelated(entity, id, origin, () => setRevision(n => n + 1))
    }

    useEffect(() => {
        setError('')
        const controller = new AbortController()
        async function load() {
            const read = path => structureApi(path, 'GET', undefined, controller.signal)
            const sub = subdivisionId && await read('subdivisions/' + subdivisionId)
            if (sub) setSubdivision(sub)
            const organization = await read('orgs/' + (sub?.org_id || orgId))
            setOrg(organization)
        }
        load().catch(e => {
            if (!controller.signal.aborted) setError(e.message)
        })
        return () => controller.abort()
    }, [orgId, subdivisionId, revision])

    return (
        <>
            <dl className={styles.fixed}>
                <RelationField
                    label="Организация" entity="orgs"
                    id={org?.id} value={org?.name}
                    onOpen={onOpenRelated && open}
                />
            </dl>
            {subdivisionId && (
                <dl className={styles.fixed}>
                    <RelationField
                        label="Подразделение" entity="subdivisions"
                        id={subdivision?.id} value={subdivision?.name}
                        onOpen={onOpenRelated && open}
                    />
                </dl>
            )}
            <CardMessage error={error} />
        </>
    )
}
