import React from 'react'
import RelationField from '../../../RecordCard/RelationField'
import RelationPicker from '../../../EntityLookup/RelationPicker'
import styles from './StructureRelations.module.css'

const columns = [
    ['Название', item => item.name],
    ['Код', item => item.code]
]

export default function StructureRelations({ hints, type, value, onChange, onOpenRelated }) {
    const path = 'subdivisions?org_id=' + value.org_id
    if (type === 'positions') {
        return (
            <div className={styles.root}>
                <RelationPicker label="Организация" objectName="организацию"
                    entity="orgs" columns={columns} hint={hints?.org}
                    id={value.org_id} name={value.org_name} onOpen={onOpenRelated}
                    onChange={org => onChange({
                        org_id: org?.id ?? null,
                        org_name: org?.name ?? null,
                        subdivision_id: null,
                        subdivision_name: null
                    })} />
                <RelationPicker label="Подразделение" objectName="подразделение"
                    entity="subdivisions" path={path} columns={columns} hint={hints?.subdivision}
                    disabled={!value.org_id} id={value.subdivision_id}
                    name={value.subdivision_name} onOpen={onOpenRelated}
                    onChange={sub => onChange({
                        subdivision_id: sub?.id ?? null,
                        subdivision_name: sub?.name ?? null
                    })} />
            </div>
        )
    }
    if (type !== 'subdivisions') return null
    return (
        <div className={styles.root}>
            {value.id ? (
                <dl className={styles.fixed}>
                    <RelationField label="Организация" entity="orgs" id={value.org_id}
                        value={value.org_name} onOpen={onOpenRelated} />
                </dl>
            ) : (
                <RelationPicker label="Организация" objectName="организацию"
                    entity="orgs" columns={columns} hint={hints?.org}
                    id={value.org_id} name={value.org_name} onOpen={onOpenRelated}
                    onChange={org => onChange({
                        org_id: org?.id ?? null, org_name: org?.name ?? null,
                        parent_id: null, parent_name: null
                    })} />
            )}
            <ParentPicker value={value} onChange={onChange} onOpen={onOpenRelated} />
        </div>
    )
}

const parentColumns = [['Название', item => item.name], ['Организация', item => item.org_name]]

export function ParentPicker({ value, onChange, onOpen, disabled }) {
    const params = new URLSearchParams()
    if (value.org_id) params.set('org_id', value.org_id)
    if (value.id) params.set('exclude_id', value.id)
    return (
        <RelationPicker label="Родительское подразделение" objectName="родительское подразделение"
            entity="subdivisions" path={params.size ? 'subdivisions?' + params : 'subdivisions'}
            columns={parentColumns} disabled={disabled} onOpen={onOpen}
            id={value.parent_id} name={value.parent_name}
            onChange={item => onChange({
                parent_id: item?.id ?? null, parent_name: item?.name ?? null,
                ...(!value.org_id && item ? { org_id: item.org_id, org_name: item.org_name } : {})
            })} />
    )
}
