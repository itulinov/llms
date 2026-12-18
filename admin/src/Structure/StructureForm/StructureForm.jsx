import React from 'react'
import RelationPicker from '../../EntityLookup/RelationPicker'
import PositionCommonField from './PositionCommonField'
import StructureField from './StructureField'
import StructureRelations from './StructureRelations'
import { configs } from '../helpers'
import styles from './StructureForm.module.css'

const employeeColumns = [
    ['ФИО', item => item.fullname],
    ['Код', item => item.code],
    ['Основная должность', item => item.position_name],
    ['Подразделение', item => item.subdivision_name],
    ['Статус', item => item.is_dismiss ? 'Уволен' : 'Работает']
]

export default function StructureForm({ model, formId }) {
    const { editor, save, setEditor, setDirty } = model
    const { type, value } = editor
    const { fields } = configs[type]

    function updateFields(changes) {
        setEditor({ ...editor, value: { ...value, ...changes } })
        setDirty(true)
    }

    function group(names) {
        return (
            <div className={styles.group}>
                {names.map(name => (
                    <StructureField
                        key={name}
                        name={name}
                        label={fields[name]}
                        hint={['positions', 'subdivisions'].includes(type) && name === 'name' ? model.hints?.name || '' : undefined}
                        statuses={configs[type].statuses}
                        card={value}
                        onChange={updateFields}
                    />
                ))}
            </div>
        )
    }

    function invalid(event) {
        if (!['positions', 'subdivisions'].includes(type) || !event.target.validity.valueMissing) return
        event.preventDefault()
        event.target.focus()
        model.showErrors()
    }

    return (
        <form className={styles.root} id={formId} onSubmit={save} onInvalid={invalid}>
            {group(['code', 'name', type === 'orgs' ? 'disp_name' : 'status'])}
            {type === 'positions' && (
                <>
                    <div className={styles.group}>
                        <RelationPicker label="Сотрудник" objectName="сотрудника"
                            entity="collaborators" path="collaborators?status=all" columns={employeeColumns}
                            id={value.collaborator_id} name={value.collaborator_fullname}
                            onOpen={model.openStructureRelation}
                            onChange={item => updateFields({
                                collaborator_id: item?.id ?? null,
                                collaborator_fullname: item?.fullname ?? null
                            })} />
                    </div>
                    <div className={styles.group}>
                        <PositionCommonField value={value} onChange={updateFields} onOpen={model.openStructureRelation} />
                    </div>
                </>
            )}
            {type === 'subdivisions' && group(['formed_date', 'disbanded_date', 'is_disbanded'])}
            {type === 'positions' && group(['start_date', 'finish_date', 'is_boss'])}
            <StructureRelations
                hints={model.hints}
                type={type}
                value={value}
                onChange={updateFields}
                onOpenRelated={model.openStructureRelation}
            />
        </form>
    )
}
